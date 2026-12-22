package platform

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"sync"
	"time"

	googleauth "cloud.google.com/go/auth"
	"cloud.google.com/go/auth/credentials"
	"cloud.google.com/go/auth/credentials/externalaccount"
	"cloud.google.com/go/auth/oauth2adapt"
	"github.com/aws/aws-sdk-go-v2/aws"
	v4 "github.com/aws/aws-sdk-go-v2/aws/signer/v4"
	awsconfig "github.com/aws/aws-sdk-go-v2/config"
	"github.com/aws/aws-sdk-go-v2/credentials/stscreds"
	"github.com/aws/aws-sdk-go-v2/service/sts"
	"github.com/urmzd/humagen-sdk/agent/provider/workload"
	oauth2google "golang.org/x/oauth2/google"

	"github.com/urmzd/humagen/internal/dataguard"
	"github.com/urmzd/humagen/pkg/spec"
)

// Models on a cloud. A model block with vertex or bedrock reaches the same
// kind of model through Google Cloud or AWS. It signs in with a key where the
// cloud takes one, as the server itself, or with workload identity
// federation: the server's identity token exchanged for the cloud's
// short-lived credentials. Nothing here keeps a long-lived secret.

const (
	cloudPlatformScope = "https://www.googleapis.com/auth/cloud-platform"
	// awsAudience is the audience AWS STS expects of an identity token.
	awsAudience = "sts.amazonaws.com"
	// bedrockService is what a request to Bedrock's address is signed for.
	bedrockService = "bedrock-mantle"
	// cloudProbeTimeout bounds one check of a cloud provider.
	cloudProbeTimeout = 10 * time.Second
	// maxModelSignIns bounds the workspace sign-ins kept between turns.
	maxModelSignIns = 256
)

// modelSignIn is how a model block signs in without a key. It is built once
// per block, so every turn shares its cached tokens.
type modelSignIn struct {
	// identity is a vendor API's own federation (Anthropic, OpenAI,
	// Fireworks).
	identity *workload.Identity
	google   *googleauth.Credentials
	aws      aws.CredentialsProvider
	// workspace says a workspace named the block: a vendor's SDK may then
	// send nothing it finds in the server's environment to its address.
	workspace bool
}

// newModelSignIn builds what b signs in with. keyed says b has a key, which
// then is used instead of the server's AWS credentials.
func newModelSignIn(ctx context.Context, kind string, b spec.ModelBlock, keyed bool) (*modelSignIn, error) {
	var (
		in  modelSignIn
		err error
	)
	switch {
	case b.Vertex != nil:
		in.google, err = googleCredentials(b)
	case b.Bedrock != nil && !keyed:
		in.aws, err = awsCredentials(ctx, b)
	case b.Bedrock == nil:
		in.identity, err = workloadIdentity(kind, b, "")
	}
	if err != nil {
		return nil, err
	}
	return &in, nil
}

// identitySource is where a cloud block's identity token comes from.
// audience is what a gcp source asks for when the block names none.
func identitySource(w *spec.WorkloadIdentity, audience string) (workload.Source, error) {
	if w.Source == spec.WorkloadSourceFile {
		return workload.File(w.TokenFile), nil
	}
	if w.Audience != "" {
		audience = w.Audience
	}
	return workload.NewGCP(workload.GCPConfig{Audience: audience})
}

type googleSubject struct{ workload.Source }

func (s googleSubject) SubjectToken(ctx context.Context, _ *externalaccount.RequestOptions) (string, error) {
	return s.Token(ctx)
}

// googleCredentials are the server's own, or its identity token exchanged at
// Google's token service.
func googleCredentials(b spec.ModelBlock) (*googleauth.Credentials, error) {
	w := b.WorkloadIdentity
	if w == nil {
		c, err := credentials.DetectDefault(&credentials.DetectOptions{Scopes: []string{cloudPlatformScope}})
		if err != nil {
			return nil, errors.New("this server has no Google credentials of its own (Application Default Credentials)")
		}
		return c, nil
	}
	src, err := identitySource(w, "https:"+w.IdentityProvider)
	if err != nil {
		return nil, err
	}
	o := &externalaccount.Options{
		Audience:             w.IdentityProvider,
		SubjectTokenType:     "urn:ietf:params:oauth:token-type:jwt",
		SubjectTokenProvider: googleSubject{src},
		Scopes:               []string{cloudPlatformScope},
	}
	if w.ServiceAccount != "" {
		o.ServiceAccountImpersonationURL = "https://iamcredentials.googleapis.com/v1/projects/-/serviceAccounts/" +
			url.PathEscape(w.ServiceAccount) + ":generateAccessToken"
	}
	return externalaccount.NewCredentials(o)
}

// oauthCredentials is c as Anthropic's Vertex client takes it.
func oauthCredentials(c *googleauth.Credentials) *oauth2google.Credentials {
	return &oauth2google.Credentials{TokenSource: oauth2adapt.TokenSourceFromTokenProvider(c)}
}

type awsSubject struct{ workload.Source }

// GetIdentityToken implements stscreds.IdentityTokenRetriever.
func (s awsSubject) GetIdentityToken() ([]byte, error) {
	ctx, cancel := context.WithTimeout(context.Background(), cloudProbeTimeout)
	defer cancel()
	t, err := s.Token(ctx)
	return []byte(t), err
}

// awsCredentials are the server's own, or the role its identity token
// assumes (AssumeRoleWithWebIdentity).
func awsCredentials(ctx context.Context, b spec.ModelBlock) (aws.CredentialsProvider, error) {
	w := b.WorkloadIdentity
	if w == nil {
		cfg, err := awsconfig.LoadDefaultConfig(ctx, awsconfig.WithRegion(b.Bedrock.Region))
		if err != nil {
			return nil, errors.New("this server's AWS configuration could not be read")
		}
		return cfg.Credentials, nil
	}
	src, err := identitySource(w, awsAudience)
	if err != nil {
		return nil, err
	}
	client := sts.New(sts.Options{Region: b.Bedrock.Region})
	return aws.NewCredentialsCache(stscreds.NewWebIdentityRoleProvider(client, w.ServiceAccount, awsSubject{src},
		func(o *stscreds.WebIdentityRoleOptions) { o.RoleSessionName = "humagen" })), nil
}

// bedrockTransport signs each request to one Bedrock region, with a key or
// with AWS credentials, as the last thing before it is sent. It sends a
// credential nowhere else.
type bedrockTransport struct {
	region string
	key    string
	creds  aws.CredentialsProvider
	next   http.RoundTripper
}

func (t bedrockTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	var body []byte
	if r.Body != nil {
		var err error
		body, err = io.ReadAll(r.Body)
		_ = r.Body.Close()
		if err != nil {
			return nil, err
		}
	}
	host := "bedrock-mantle." + t.region + ".api.aws"
	if r.URL.Scheme != "https" || r.URL.Host != host || (r.Host != "" && r.Host != host) {
		return nil, errors.New("bedrock: unexpected inference destination")
	}
	req := r.Clone(r.Context())
	req.Body, req.GetBody, req.ContentLength = http.NoBody, nil, int64(len(body))
	if len(body) > 0 {
		req.Body = io.NopCloser(bytes.NewReader(body))
	}
	req.Header.Del("X-Api-Key")
	req.Header.Del("Authorization")
	if t.key != "" {
		req.Header.Set("Authorization", "Bearer "+t.key)
		return t.next.RoundTrip(req)
	}
	creds, err := t.creds.Retrieve(r.Context())
	if err != nil {
		if r.Context().Err() != nil {
			return nil, r.Context().Err()
		}
		// AWS's error may repeat the request, so only what it means is said.
		return nil, errors.New("bedrock: AWS did not accept this server's identity, or it has no AWS credentials")
	}
	sum := sha256.Sum256(body)
	if err := v4.NewSigner().SignHTTP(r.Context(), creds, req, hex.EncodeToString(sum[:]), bedrockService, t.region, time.Now()); err != nil {
		return nil, errors.New("bedrock: the request could not be signed")
	}
	return t.next.RoundTrip(req)
}

// noRedirect is an HTTP client over next that follows no redirect, which
// would carry a request to another host.
func noRedirect(next http.RoundTripper) *http.Client {
	return &http.Client{Transport: next, CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
}

// bedrockModel is a model's name on Bedrock's Anthropic API, and its name in
// the catalog: a person may write either.
func bedrockModel(model string) (wire, known string) {
	known = strings.TrimPrefix(model, "anthropic.")
	return "anthropic." + known, known
}

// signIn is the sign-in of a workspace's block, kept between turns so that
// they share its tokens.
func (w *ModelFactories) signIn(kind string, b spec.ModelBlock, keyed bool) (*modelSignIn, error) {
	if b.Vertex == nil && b.Bedrock == nil && b.WorkloadIdentity == nil {
		return &modelSignIn{workspace: true}, nil
	}
	if w == nil {
		return newModelSignIn(context.Background(), kind, b, keyed)
	}
	raw, err := json.Marshal(struct {
		Kind    string
		Vertex  *spec.Vertex
		Bedrock *spec.Bedrock
		ID      *spec.WorkloadIdentity
		Keyed   bool
	}{kind, b.Vertex, b.Bedrock, b.WorkloadIdentity, keyed})
	if err != nil {
		return nil, err
	}
	w.signIns.mu.Lock()
	defer w.signIns.mu.Unlock()
	if in := w.signIns.byBlock[string(raw)]; in != nil {
		return in, nil
	}
	in, err := newModelSignIn(context.Background(), kind, b, keyed)
	if err != nil {
		return nil, err
	}
	in.workspace = true
	w.guardExchange(kind, in)
	if w.signIns.byBlock == nil || len(w.signIns.byBlock) >= maxModelSignIns {
		w.signIns.byBlock = map[string]*modelSignIn{}
	}
	w.signIns.byBlock[string(raw)] = in
	return in, nil
}

// guardExchange lets the data guard's client carry the identity's own token
// exchange, and nothing else like it.
func (w *ModelFactories) guardExchange(kind string, in *modelSignIn) {
	if w == nil || w.protection == nil || in.identity == nil {
		return
	}
	if x := dataguard.NewWorkloadExchange(kind, in.identity); x != nil {
		in.identity.Source = x
	}
}

type modelSignIns struct {
	mu      sync.Mutex
	byBlock map[string]*modelSignIn
}

// CloudProbe checks a block that signs in through a cloud or with an identity
// token, spending no tokens: Bedrock lists its models, Vertex AI gives an
// access token, and a vendor's federation has its identity token read. It is
// nil for any other block.
func CloudProbe(kind string, b spec.ModelBlock, keyOf KeyFunc) Probe {
	if b.Vertex == nil && b.Bedrock == nil && b.WorkloadIdentity == nil {
		return nil
	}
	return func(ctx context.Context) error {
		ctx, cancel := context.WithTimeout(ctx, cloudProbeTimeout)
		defer cancel()
		key, err := keyOf(ctx)
		if err != nil {
			return err
		}
		in, err := newModelSignIn(ctx, kind, b, key != "")
		if err != nil {
			return err
		}
		switch {
		case in.google != nil:
			if _, err := in.google.Token(ctx); err != nil {
				return errors.New("google did not accept this server's identity")
			}
		case in.identity != nil:
			if _, err := in.identity.Source.Token(ctx); err != nil {
				return errors.New("this server has no identity token to sign in with")
			}
		case b.Bedrock != nil:
			req, err := http.NewRequestWithContext(ctx, http.MethodGet, "https://bedrock-mantle."+b.Bedrock.Region+".api.aws/v1/models", nil)
			if err != nil {
				return err
			}
			res, err := noRedirect(bedrockTransport{b.Bedrock.Region, key, in.aws, http.DefaultTransport}).Do(req)
			if err != nil {
				return fmt.Errorf("unreachable: %w", err)
			}
			_ = res.Body.Close()
			if res.StatusCode >= 300 {
				return fmt.Errorf("amazon bedrock answered %d", res.StatusCode)
			}
		}
		return nil
	}
}
