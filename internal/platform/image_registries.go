package platform

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/netip"
	"regexp"
	"slices"
	"strings"
	"time"

	"github.com/urmzd/humagen-sdk/netguard"

	"github.com/urmzd/humagen/pkg/auth"
	"github.com/urmzd/humagen/pkg/images"
	"github.com/urmzd/humagen/pkg/state"
)

// The registries a workspace's administrators let its images come from,
// beside the deployment's (ImageConfig.Registries). The sandbox host fetches
// from them, so one names a public host and nothing on the server's network.

// MaxWorkspaceRegistries bounds how many registries a workspace adds.
const MaxWorkspaceRegistries = 10

// registryTimeout bounds looking a registry up.
const registryTimeout = 5 * time.Second

// imageRegistriesKey is the record they are kept under, in the settings
// namespace.
const imageRegistriesKey = "image-registries"

type imageRegistries struct {
	Registries []string  `json:"registries"`
	SetBy      string    `json:"set_by"`
	SetAt      time.Time `json:"set_at"`
}

// publicHost is a DNS name with a dot in it: no address, port or bare name.
var publicHost = regexp.MustCompile(`^([a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?\.)+[a-z][a-z0-9-]{0,61}[a-z0-9]$`)

func checkRegistry(host string) error {
	private := slices.ContainsFunc([]string{".localhost", ".local", ".internal", ".lan", ".home.arpa"}, func(s string) bool { return strings.HasSuffix(host, s) })
	if len(host) > 253 || private || !publicHost.MatchString(host) {
		return fmt.Errorf("%w: a registry is a public host name, such as ghcr.io", images.ErrInvalid)
	}
	return nil
}

// WorkspaceRegistries are the registries tenant's administrators added.
func (p *Platform) WorkspaceRegistries(tenant string) []string {
	if p.settings.rec.st == nil {
		return []string{}
	}
	var v imageRegistries
	if _, err := p.settings.rec.lookup(tenant, imageRegistriesKey, &v); err != nil {
		if !errors.Is(err, state.ErrNotFound) {
			p.log.Error("platform: the workspace's image registries could not be read", "tenant", tenant, "error", err)
		}
		return []string{}
	}
	return append([]string{}, v.Registries...)
}

// SetWorkspaceRegistries replaces the registries who's workspace adds. An
// image from one taken away can no longer be run.
func (p *Platform) SetWorkspaceRegistries(who auth.Principal, registries []string) error {
	if !who.Can(auth.ClientsWrite) {
		return auth.ErrForbidden
	}
	if !p.imagesOn() {
		return ErrImages
	}
	next := imageRegistries{Registries: []string{}, SetBy: who.Subject, SetAt: p.now()}
	for _, r := range registries {
		r = strings.ToLower(strings.TrimSpace(r))
		if err := checkRegistry(r); err != nil {
			return err
		}
		if !slices.Contains(next.Registries, r) {
			next.Registries = append(next.Registries, r)
		}
	}
	if len(next.Registries) > MaxWorkspaceRegistries {
		return fmt.Errorf("%w: a workspace adds at most %d registries", images.ErrInvalid, MaxWorkspaceRegistries)
	}
	op, err := recordOp(who.Tenant, imageRegistriesKey, next, 0)
	if err != nil {
		return err
	}
	if err := p.settings.rec.write(op); err != nil {
		return err
	}
	p.log.Info("platform: image registries set", "tenant", who.Tenant, "registries", next.Registries, "by", who.Subject)
	return nil
}

// checkRegistryHost refuses to pull from a registry only a workspace named
// when its host is on a private network, so an image reference cannot make
// the sandbox host reach one. The deployment's own registries may be anywhere.
func (p *Platform) checkRegistryHost(ctx context.Context, ref string) error {
	host := images.Registry(ref)
	c := p.cfg.SandboxImages
	if slices.Contains(c.Registries, host) {
		return nil
	}
	resolve := c.Resolve
	if resolve == nil {
		resolve = func(ctx context.Context, host string) ([]netip.Addr, error) {
			return net.DefaultResolver.LookupNetIP(ctx, "ip", host)
		}
	}
	ctx, cancel := context.WithTimeout(ctx, registryTimeout)
	defer cancel()
	addrs, err := resolve(ctx, host)
	if err != nil || len(addrs) == 0 {
		return fmt.Errorf("the registry %s could not be found", host)
	}
	for _, a := range addrs {
		if netguard.PublicOnly(a.Unmap()) != nil {
			return fmt.Errorf("the registry %s is not on the public internet", host)
		}
	}
	return nil
}
