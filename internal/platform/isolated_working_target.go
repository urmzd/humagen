package platform

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"strconv"
	"strings"
	"time"

	"github.com/urmzd/humagen-sdk/orchestration/isolation"
	"github.com/urmzd/humagen-sdk/sandbox/workspace"
	"github.com/urmzd/humagen/pkg/drive"
)

const workingFileCommandTimeout = 15 * time.Second

// Commands here run in the workload compartment. File paths and limits are
// arguments, and stdout is capped on the host as well as at the source.
const readIsolatedWorkingFile = `
base=$(pwd -P) || exit 4
[ -f "./$1" ] && [ ! -L "./$1" ] || exit 3
exec 3< "./$1" || exit 3
# Darwin has no procfs. F_GETPATH resolves the open descriptor, so a
# rename cannot redirect the subsequent read to a different file.
if [ "$(uname -s)" = Darwin ]; then
  /usr/bin/perl -e '
    open my $fh, "<&=3" or exit 4;
    my $path = "\0" x 1024;
    fcntl($fh, 50, $path) or exit 4;
    exit 4 unless index($path, "$ARGV[0]/") == 0 && -f $fh;
    printf "%o\n", (stat $fh)[2] & 07777;
  ' "$base" || exit 4
  exec head -c "$2" <&3
fi
opened=$(readlink /proc/self/fd/3) || exit 4
case "$opened" in "$base"/*) ;; *) exit 4;; esac
[ -f /proc/self/fd/3 ] || exit 3
mode=$(stat -L -c %a -- /proc/self/fd/3) || exit 4
printf '%s\n' "$mode" || exit 4
exec head -c "$2" <&3
`

const writeIsolatedWorkingFile = `
base=$(pwd -P) || exit 4
name=${1##*/}
rest=${1%/*}
if [ "$rest" != "$1" ]; then
  while [ -n "$rest" ]; do
    part=${rest%%/*}
    if [ "$part" = "$rest" ]; then rest=; else rest=${rest#*/}; fi
    [ ! -L "./$part" ] || exit 4
    mkdir -p -- "./$part" && cd "./$part" || exit 4
    case $(pwd -P) in "$base"/*) ;; *) exit 4;; esac
  done
fi
[ ! -L "./$name" ] || exit 4
[ ! -d "./$name" ] || rmdir -- "./$name" || exit 4
mode=$2
if [ "$mode" = keep ]; then
  mode=0600
  [ -x "./$name" ] && mode=0700
fi
tmp=$(mktemp .humagen-file.XXXXXXXX) || exit 4
trap 'rm -f -- "$tmp"' EXIT
cat > "$tmp" && chmod "$mode" "$tmp" || exit 4
if [ "$(uname -s)" = Darwin ]; then
  /usr/bin/perl -e 'rename $ARGV[0], $ARGV[1] or exit 4' -- "$tmp" "./$name"
else
  mv -fT -- "$tmp" "./$name"
fi
`

var errWorkingOutputBound = errors.New("isolated working files: output exceeds its byte limit")

type workingOutput struct {
	buf   bytes.Buffer
	limit int
	over  bool
}

func (b *workingOutput) Write(p []byte) (int, error) {
	space := b.limit - b.buf.Len()
	if len(p) > space {
		b.over = true
		n, _ := b.buf.Write(p[:space])
		return n, errWorkingOutputBound
	}
	return b.buf.Write(p)
}

type isolatedWorkingTarget struct {
	ctx  context.Context
	inst isolation.Instance
}

func (t isolatedWorkingTarget) keys() ([]string, error) {
	// List no more than the number of bytes the maximum valid manifest needs.
	// Unlike Workspace.List, this also bounds output before it reaches memory.
	out := &workingOutput{limit: drive.MaxWorkingFiles * (drive.MaxWorkingPathBytes + 3)}
	status, err := t.inst.Exec(t.ctx, isolation.Command{
		Argv: []string{"find", ".", "-type", "f", "-print0"}, Timeout: workingFileCommandTimeout,
	}, isolation.Stdio{Stdout: out})
	if out.over {
		return nil, fmt.Errorf("%w: working file names exceed their byte limit", drive.ErrTooLarge)
	}
	if err != nil {
		return nil, err
	}
	if status.Code != 0 {
		return nil, fmt.Errorf("list isolated working files: exit %d", status.Code)
	}
	if out.buf.Len() == 0 {
		return nil, nil
	}
	parts := bytes.Split(out.buf.Bytes(), []byte{0})
	if len(parts) > drive.MaxWorkingFiles+1 || len(parts[len(parts)-1]) != 0 {
		return nil, fmt.Errorf("%w: the isolated work directory exceeds %d files", drive.ErrTooLarge, drive.MaxWorkingFiles)
	}
	names := make([]string, 0, len(parts)-1)
	for _, part := range parts[:len(parts)-1] {
		key, ok := strings.CutPrefix(string(part), "./")
		if !ok || !workspace.ValidKey(key) || len(key) > drive.MaxWorkingPathBytes {
			return nil, fmt.Errorf("%w: unusable isolated working file name", drive.ErrInvalid)
		}
		names = append(names, key)
	}
	return names, nil
}

func (t isolatedWorkingTarget) Walk(dir string, fn func(string, int64) error) error {
	names, err := t.keys()
	if err != nil {
		return err
	}
	for _, name := range names {
		// Diff measures the opened file, so this does not need a separate stat
		// or trust a listing's file sizes.
		if err := fn(dir+"/"+name, 0); err != nil {
			return err
		}
	}
	return nil
}

func isolatedWorkingKey(name string) (string, error) {
	key, ok := strings.CutPrefix(name, "work/")
	if !ok || !workspace.ValidKey(key) || len(key) > drive.MaxWorkingPathBytes {
		return "", fmt.Errorf("%w: unusable isolated working file name", drive.ErrInvalid)
	}
	return key, nil
}

func (t isolatedWorkingTarget) ReadWorkingFile(name string, limit int64) ([]byte, bool, error) {
	key, err := isolatedWorkingKey(name)
	if err != nil {
		return nil, false, err
	}
	if limit < 0 || limit > drive.MaxWorkingFileBytes {
		return nil, false, fmt.Errorf("%w: invalid working file read limit", drive.ErrInvalid)
	}
	// At most four octal mode digits, a newline and one overflow byte.
	out := &workingOutput{limit: int(limit) + 6}
	status, err := t.inst.Exec(t.ctx, isolation.Command{
		Argv:    []string{"sh", "-c", readIsolatedWorkingFile, "read-working-file", key, strconv.FormatInt(limit+1, 10)},
		Timeout: workingFileCommandTimeout,
	}, isolation.Stdio{Stdout: out})
	if out.over {
		return nil, false, fmt.Errorf("%w: %s exceeds %d bytes", drive.ErrTooLarge, key, limit)
	}
	if err != nil {
		return nil, false, err
	}
	if status.Code == 3 {
		return nil, false, fmt.Errorf("%w: %s", workspace.ErrNotFound, key)
	}
	if status.Code != 0 {
		return nil, false, fmt.Errorf("read isolated working file %s: exit %d", key, status.Code)
	}
	mode, content, ok := bytes.Cut(out.buf.Bytes(), []byte{'\n'})
	bits, err := strconv.ParseUint(string(mode), 8, 16)
	if !ok || len(mode) > 4 || err != nil {
		return nil, false, fmt.Errorf("%w: invalid mode for %s", drive.ErrInvalid, key)
	}
	if int64(len(content)) > limit {
		return nil, false, fmt.Errorf("%w: %s exceeds %d bytes", drive.ErrTooLarge, key, limit)
	}
	return content, bits&0o111 != 0, nil
}

func (t isolatedWorkingTarget) WriteWorkingFile(name string, content []byte, executable bool) error {
	mode := "0600"
	if executable {
		mode = "0700"
	}
	return t.write(name, content, mode)
}

func (t isolatedWorkingTarget) write(name string, content []byte, mode string) error {
	key, err := isolatedWorkingKey(name)
	if err != nil {
		return err
	}
	status, err := t.inst.Exec(t.ctx, isolation.Command{
		Argv: []string{"sh", "-c", writeIsolatedWorkingFile, "write-working-file", key, mode}, Timeout: workingFileCommandTimeout,
	}, isolation.Stdio{Stdin: bytes.NewReader(content)})
	if err != nil {
		return err
	}
	if status.Code != 0 {
		return fmt.Errorf("write isolated working file %s: exit %d", key, status.Code)
	}
	return nil
}

func (t isolatedWorkingTarget) ReadFile(name string) ([]byte, error) {
	b, _, err := t.ReadWorkingFile(name, drive.MaxWorkingFileBytes)
	return b, err
}

func (t isolatedWorkingTarget) WriteFile(name string, content []byte) error {
	return t.write(name, content, "keep")
}

func (t isolatedWorkingTarget) Remove(name string) error {
	key, err := isolatedWorkingKey(name)
	if err != nil {
		return err
	}
	return t.inst.Files().Delete(t.ctx, key)
}
