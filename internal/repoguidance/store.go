package repoguidance

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"strings"

	"github.com/urmzd/humagen-sdk/agent/projectcontext"
	"github.com/urmzd/humagen-sdk/agent/skills"
	"github.com/urmzd/humagen/pkg/blob"
)

// Allow JSON encoding overhead beyond the Humagen SDK's raw discovery budget, including
// base64 for supporting files. Reject any snapshot larger than this.
const maxSnapshotBytes = 32 << 20

const digestPrefix = "sha256:"

// ErrIntegrity reports an invalid pin or a stored snapshot that does not match it.
var ErrIntegrity = errors.New("repository guidance: snapshot integrity check failed")

// Pin identifies a manifest and the exact bytes stored for it. Digest is
// the Humagen SDK's digest of discovery and its options. SHA256 also covers the origin
// and the attached skill files. The tenant is supplied at lookup.
type Pin struct {
	Repository string `json:"repository"`
	Ref        string `json:"ref"`
	Digest     string `json:"digest"`
	SHA256     string `json:"sha256"`
}

type snapshot struct {
	Manifest projectcontext.Manifest `json:"manifest"`
	// Each entry holds the file bytes for the skill at the same position in
	// Manifest.Skills. The Humagen SDK omits file bytes from the manifest's own JSON.
	Resources []map[string][]byte `json:"resources,omitempty"`
}

// Save stores the immutable snapshot in the tenant's blob namespace and
// returns its pin only after the store confirms the write.
func Save(ctx context.Context, store blob.Store, tenant string, manifest projectcontext.Manifest) (Pin, error) {
	pin := Pin{Repository: manifest.Origin.Repository, Ref: manifest.Origin.Ref, Digest: manifest.Digest}
	if !pin.validIdentity() {
		return Pin{}, fmt.Errorf("%w: manifest needs a repository, full commit SHA, and digest", ErrIntegrity)
	}

	resources, err := snapshotResources(manifest)
	if err != nil {
		return Pin{}, err
	}
	data, err := json.Marshal(snapshot{Manifest: manifest, Resources: resources})
	if err != nil {
		return Pin{}, fmt.Errorf("repository guidance: encode snapshot: %w", err)
	}
	if len(data) > maxSnapshotBytes {
		return Pin{}, fmt.Errorf("repository guidance: snapshot: %w", blob.ErrTooLarge)
	}
	pin.SHA256 = hash(data)
	info, err := store.Put(ctx, tenant, pin.key(), bytes.NewReader(data), maxSnapshotBytes)
	if err != nil {
		return Pin{}, fmt.Errorf("repository guidance: store snapshot: %w", err)
	}
	if info.Size != int64(len(data)) || info.SHA256 != pin.SHA256 {
		return Pin{}, fmt.Errorf("%w: stored snapshot does not match the write", ErrIntegrity)
	}
	return pin, nil
}

// Load checks the pinned SHA-256 and manifest identity before returning any
// snapshot. A missing or damaged snapshot is never replaced from live files.
func Load(ctx context.Context, store blob.Store, tenant string, pin Pin) (projectcontext.Manifest, error) {
	if !pin.validIdentity() || !canonicalSHA256(pin.SHA256) {
		return projectcontext.Manifest{}, fmt.Errorf("%w: invalid pin", ErrIntegrity)
	}
	r, info, err := store.Get(ctx, tenant, pin.key())
	if err != nil {
		return projectcontext.Manifest{}, fmt.Errorf("repository guidance: open snapshot: %w", err)
	}
	defer func() { _ = r.Close() }()
	if info.Size > maxSnapshotBytes {
		return projectcontext.Manifest{}, fmt.Errorf("repository guidance: snapshot: %w", blob.ErrTooLarge)
	}
	if info.SHA256 != pin.SHA256 {
		return projectcontext.Manifest{}, fmt.Errorf("%w: blob checksum differs from the pin", ErrIntegrity)
	}

	data, err := io.ReadAll(io.LimitReader(r, maxSnapshotBytes+1))
	if err != nil {
		return projectcontext.Manifest{}, fmt.Errorf("repository guidance: read snapshot: %w", err)
	}
	if len(data) > maxSnapshotBytes {
		return projectcontext.Manifest{}, fmt.Errorf("repository guidance: snapshot: %w", blob.ErrTooLarge)
	}
	if info.Size != int64(len(data)) || hash(data) != pin.SHA256 {
		return projectcontext.Manifest{}, fmt.Errorf("%w: snapshot bytes differ from the pin", ErrIntegrity)
	}
	var saved snapshot
	if err := json.Unmarshal(data, &saved); err != nil {
		return projectcontext.Manifest{}, fmt.Errorf("%w: decode snapshot: %w", ErrIntegrity, err)
	}
	manifest := saved.Manifest
	if manifest.Origin.Repository != pin.Repository || manifest.Origin.Ref != pin.Ref || manifest.Digest != pin.Digest {
		return projectcontext.Manifest{}, fmt.Errorf("%w: manifest identity differs from the pin", ErrIntegrity)
	}
	if len(saved.Resources) != 0 && len(saved.Resources) != len(manifest.Skills) {
		return projectcontext.Manifest{}, fmt.Errorf("%w: skill resources do not match the manifest", ErrIntegrity)
	}
	for i := range manifest.Skills {
		var files map[string][]byte
		if len(saved.Resources) != 0 {
			files = saved.Resources[i]
		}
		skill := &manifest.Skills[i]
		if len(files) == 0 && len(skill.Package.Resources) == 0 {
			continue
		}
		skill.Package, err = skills.RestoreResources(skill.Package, files)
		if err != nil {
			return projectcontext.Manifest{}, fmt.Errorf("%w: restore skill resources: %w", ErrIntegrity, err)
		}
	}
	return manifest, nil
}

func snapshotResources(manifest projectcontext.Manifest) ([]map[string][]byte, error) {
	limits := projectcontext.DefaultLimits()
	remaining := limits.ManifestBytes
	var resources []map[string][]byte
	for i, skill := range manifest.Skills {
		if len(skill.Package.Resources) == 0 {
			continue
		}
		if resources == nil {
			resources = make([]map[string][]byte, len(manifest.Skills))
		}
		files := make(map[string][]byte, len(skill.Package.Resources))
		for _, resource := range skill.Package.Resources {
			if resource.Size < 0 || resource.Size > min(remaining, limits.SkillFileBytes) {
				return nil, fmt.Errorf("repository guidance: skill resources: %w", blob.ErrTooLarge)
			}
			data, _, err := skill.Package.ReadResource(resource.Path, limits.SkillFileBytes)
			if err != nil {
				return nil, fmt.Errorf("%w: read skill resource: %w", ErrIntegrity, err)
			}
			if int64(len(data)) != resource.Size {
				return nil, fmt.Errorf("%w: skill resource size differs from the manifest", ErrIntegrity)
			}
			files[resource.Path] = data
			remaining -= resource.Size
		}
		resources[i] = files
	}
	return resources, nil
}

func (p Pin) validIdentity() bool {
	digest, ok := strings.CutPrefix(p.Digest, digestPrefix)
	return ok && canonicalSHA256(digest) && validOrigin(p.Repository, p.Ref)
}

func (p Pin) key() string {
	return "repository-guidance/v1/" + strings.TrimPrefix(p.Digest, digestPrefix) + "/" + p.SHA256
}

func canonicalSHA256(s string) bool {
	return validHex(s, sha256.Size*2) && strings.ToLower(s) == s
}

func hash(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}
