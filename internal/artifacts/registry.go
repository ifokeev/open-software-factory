package artifacts

import (
	"context"
	"fmt"
	"net/http"
	"os"
	"strings"
	"time"

	"github.com/ifokeev/open-software-factory/internal/githubapp"
	"github.com/ifokeev/open-software-factory/internal/secrets"
	"github.com/ifokeev/open-software-factory/internal/spec"
	"github.com/ifokeev/open-software-factory/internal/state"
)

// ResolveOptions configures ResolveStore when attaching an artifacts/<id>.yaml backend.
type ResolveOptions struct {
	Factory         spec.Factory
	StoreID         string
	StoreSpec       spec.ArtifactStore
	SecretsRegistry *secrets.Registry
	HTTPClient      *http.Client
	GitHubAPIBase   string
	GitHubGitURL    string
	CloudflareAPI   string
	GoogleTokenURL  string
	GoogleSTSURL    string
	GCSAPIBase      string
	OnSecret        func(label, value string)
	Now             func() time.Time
}

// ResolvedStore pairs an initialized state.Store with its normalized metadata.
type ResolvedStore struct {
	ID     string
	Type   string
	Prefix string
	Store  state.Store
}

func parseAuthTTL(auth *spec.ArtifactAuth) time.Duration {
	if auth == nil || strings.TrimSpace(auth.TTL) == "" {
		return 15 * time.Minute
	}
	d, err := time.ParseDuration(auth.TTL)
	if err != nil || d <= 0 {
		return 15 * time.Minute
	}
	return d
}

// ResolveStore resolves parent credentials strictly through SecretsRegistry and constructs the
// requested artifact store backend with broker-only temporary credential minting.
func ResolveStore(ctx context.Context, opts ResolveOptions) (*ResolvedStore, error) {
	reg := opts.SecretsRegistry
	if reg == nil {
		reg = secrets.NewDefaultRegistry(nil)
	}
	st := opts.StoreSpec
	st.ID = opts.StoreID
	prefix := st.EffectivePrefix()
	ttl := parseAuthTTL(st.Auth)

	resolveSecret := func(label, uri string) (string, error) {
		val, err := reg.ResolveURI(ctx, opts.Factory, uri)
		if err != nil {
			return "", fmt.Errorf("artifact store %q resolve %s: %w", opts.StoreID, label, err)
		}
		if opts.OnSecret != nil && val != "" {
			opts.OnSecret(label, val)
		}
		return val, nil
	}

	nowFn := opts.Now
	if nowFn == nil {
		nowFn = time.Now
	}

	switch st.Type {
	case "local":
		return &ResolvedStore{
			ID:     opts.StoreID,
			Type:   st.Type,
			Prefix: prefix,
			Store: &LocalStore{
				FileStore: state.FileStore{BaseDir: st.Path},
			},
		}, nil

	case "r2":
		if st.Auth == nil {
			return nil, fmt.Errorf("r2 store %q requires auth", opts.StoreID)
		}
		endpoint := strings.TrimSpace(st.Endpoint)
		if endpoint == "" {
			endpoint = fmt.Sprintf("https://%s.r2.cloudflarestorage.com", st.AccountID)
		}
		var credFn S3CredFunc
		switch st.Auth.Type {
		case "temp-credentials":
			apiToken, err := resolveSecret("OSF_R2_API_TOKEN", st.Auth.APITokenRef)
			if err != nil {
				return nil, err
			}
			parentKeyID, err := resolveSecret("OSF_R2_PARENT_ACCESS_KEY_ID", st.Auth.ParentAccessKeyIDRef)
			if err != nil {
				return nil, err
			}
			credFn = func(c context.Context, keyPrefix string, write bool) (*AWSCredentials, error) {
				perm := "object-read-only"
				if write {
					perm = "object-read-write"
				}
				return MintR2TempCredentials(c, opts.HTTPClient, opts.CloudflareAPI, st.AccountID, apiToken, parentKeyID, st.Bucket, perm, []string{keyPrefix}, ttl)
			}
		case "static":
			ak, err := resolveSecret("OSF_R2_ACCESS_KEY_ID", st.Auth.AccessKeyIDRef)
			if err != nil {
				return nil, err
			}
			sk, err := resolveSecret("OSF_R2_SECRET_ACCESS_KEY", st.Auth.SecretAccessKeyRef)
			if err != nil {
				return nil, err
			}
			credFn = func(context.Context, string, bool) (*AWSCredentials, error) {
				return &AWSCredentials{AccessKeyID: ak, SecretAccessKey: sk}, nil
			}
		default:
			return nil, fmt.Errorf("unsupported r2 auth.type %q", st.Auth.Type)
		}
		return &ResolvedStore{
			ID:     opts.StoreID,
			Type:   st.Type,
			Prefix: prefix,
			Store: &S3Store{
				StoreID:        opts.StoreID,
				StoreType:      "r2",
				Bucket:         st.Bucket,
				Region:         "auto",
				Endpoint:       endpoint,
				ForcePathStyle: st.ForcePathStyle,
				Prefix:         prefix,
				HTTPClient:     opts.HTTPClient,
				Now:            nowFn,
				Creds:          credFn,
				OnSecret:       opts.OnSecret,
			},
		}, nil

	case "s3":
		if st.Auth == nil {
			return nil, fmt.Errorf("s3 store %q requires auth", opts.StoreID)
		}
		var credFn S3CredFunc
		switch st.Auth.Type {
		case "sts-assume-role":
			var ak, sk, tok string
			var err error
			if st.Auth.AccessKeyIDRef != "" {
				ak, err = resolveSecret("OSF_AWS_PARENT_ACCESS_KEY_ID", st.Auth.AccessKeyIDRef)
				if err != nil {
					return nil, err
				}
			} else {
				ak = os.Getenv("AWS_ACCESS_KEY_ID")
			}
			if st.Auth.SecretAccessKeyRef != "" {
				sk, err = resolveSecret("OSF_AWS_PARENT_SECRET_ACCESS_KEY", st.Auth.SecretAccessKeyRef)
				if err != nil {
					return nil, err
				}
			} else {
				sk = os.Getenv("AWS_SECRET_ACCESS_KEY")
				tok = os.Getenv("AWS_SESSION_TOKEN")
			}
			caller := AWSCredentials{AccessKeyID: ak, SecretAccessKey: sk, SessionToken: tok}
			credFn = func(c context.Context, keyPrefix string, write bool) (*AWSCredentials, error) {
				pol, err := BuildPrefixSessionPolicy(st.Bucket, keyPrefix, write)
				if err != nil {
					return nil, err
				}
				return AssumeRoleS3(c, opts.HTTPClient, "", st.Region, caller, st.Auth.RoleARN, "osf-"+opts.StoreID, pol, ttl, nowFn())
			}
		case "static":
			ak, err := resolveSecret("OSF_S3_ACCESS_KEY_ID", st.Auth.AccessKeyIDRef)
			if err != nil {
				return nil, err
			}
			sk, err := resolveSecret("OSF_S3_SECRET_ACCESS_KEY", st.Auth.SecretAccessKeyRef)
			if err != nil {
				return nil, err
			}
			credFn = func(context.Context, string, bool) (*AWSCredentials, error) {
				return &AWSCredentials{AccessKeyID: ak, SecretAccessKey: sk}, nil
			}
		default:
			return nil, fmt.Errorf("unsupported s3 auth.type %q", st.Auth.Type)
		}
		return &ResolvedStore{
			ID:     opts.StoreID,
			Type:   st.Type,
			Prefix: prefix,
			Store: &S3Store{
				StoreID:        opts.StoreID,
				StoreType:      "s3",
				Bucket:         st.Bucket,
				Region:         st.Region,
				Endpoint:       st.Endpoint,
				ForcePathStyle: st.ForcePathStyle,
				Prefix:         prefix,
				HTTPClient:     opts.HTTPClient,
				Now:            nowFn,
				Creds:          credFn,
				OnSecret:       opts.OnSecret,
			},
		}, nil

	case "gcs":
		if st.Auth == nil {
			return nil, fmt.Errorf("gcs store %q requires auth", opts.StoreID)
		}
		gs := &GCSStore{
			StoreID:    opts.StoreID,
			Bucket:     st.Bucket,
			Prefix:     prefix,
			APIBaseURL: opts.GCSAPIBase,
			HTTPClient: opts.HTTPClient,
			Now:        nowFn,
			OnSecret:   opts.OnSecret,
		}
		switch st.Auth.Type {
		case "downscoped-token":
			if st.Auth.ServiceAccountKeyRef == "" {
				return nil, fmt.Errorf("gcs downscoped-token store %q requires auth.serviceAccountKeyRef", opts.StoreID)
			}
			rawSA, err := resolveSecret("OSF_GCS_SA_JSON", st.Auth.ServiceAccountKeyRef)
			if err != nil {
				return nil, err
			}
			sa, rsaKey, err := ParseServiceAccountJSON([]byte(rawSA))
			if err != nil {
				return nil, err
			}
			gs.ServiceAccount = &sa
			gs.RSAKey = rsaKey
			gs.Token = func(c context.Context, keyPrefix string, write bool) (string, error) {
				return ExchangeGCSDownscopedToken(c, opts.HTTPClient, opts.GoogleTokenURL, opts.GoogleSTSURL, sa, rsaKey, st.Bucket, keyPrefix, write, nowFn())
			}
		case "access-token":
			if st.Auth.TokenRef == "" {
				return nil, fmt.Errorf("gcs access-token store %q requires auth.tokenRef", opts.StoreID)
			}
			tok, err := resolveSecret("OSF_GCS_ACCESS_TOKEN", st.Auth.TokenRef)
			if err != nil {
				return nil, err
			}
			gs.Token = func(context.Context, string, bool) (string, error) { return tok, nil }
		default:
			return nil, fmt.Errorf("unsupported gcs auth.type %q", st.Auth.Type)
		}
		return &ResolvedStore{
			ID:     opts.StoreID,
			Type:   st.Type,
			Prefix: prefix,
			Store:  gs,
		}, nil

	case "git-repo":
		gitBase := strings.TrimRight(opts.GitHubGitURL, "/")
		if gitBase == "" {
			gitBase = "https://github.com"
		}
		repoURL := gitBase + "/" + st.Repo + ".git"
		authType := "github-app"
		if st.Auth != nil && st.Auth.Type != "" {
			authType = st.Auth.Type
		}
		var tokenFn func(ctx context.Context, write bool) (string, error)
		switch authType {
		case "github-app":
			appID := opts.Factory.GitHub.AppID
			keyRef := opts.Factory.GitHub.AppPrivateKeyRef
			if st.Auth != nil && st.Auth.AppID != "" {
				appID = st.Auth.AppID
			}
			if st.Auth != nil && st.Auth.AppPrivateKeyRef != "" {
				keyRef = st.Auth.AppPrivateKeyRef
			}
			if appID == "" || keyRef == "" {
				return nil, fmt.Errorf("git-repo store %q requires github.appId and github.appPrivateKeyRef", opts.StoreID)
			}
			pemVal, err := resolveSecret("OSF_ARTIFACT_GH_APP_KEY", keyRef)
			if err != nil {
				return nil, err
			}
			rsaKey, err := githubapp.ParseRSAPrivateKey([]byte(pemVal))
			if err != nil {
				return nil, err
			}
			ghClient := &githubapp.Client{BaseURL: opts.GitHubAPIBase, HTTPClient: opts.HTTPClient}
			tokenFn = func(c context.Context, _ bool) (string, error) {
				tok, err := ghClient.MintRepoToken(c, appID, rsaKey, st.Repo)
				if err != nil {
					return "", err
				}
				return tok.Token, nil
			}
		case "token":
			tok, err := resolveSecret("OSF_ARTIFACT_GIT_TOKEN", st.Auth.TokenRef)
			if err != nil {
				return nil, err
			}
			tokenFn = func(context.Context, bool) (string, error) { return tok, nil }
		default:
			return nil, fmt.Errorf("unsupported git-repo auth.type %q", authType)
		}
		return &ResolvedStore{
			ID:     opts.StoreID,
			Type:   st.Type,
			Prefix: prefix,
			Store: &GitRepoStore{
				StoreID:  opts.StoreID,
				RepoURL:  repoURL,
				Branch:   st.EffectiveBranch(),
				Prefix:   prefix,
				TokenFn:  tokenFn,
				OnSecret: opts.OnSecret,
			},
		}, nil

	case "cloudflare-artifacts":
		if st.Auth == nil || st.Auth.APITokenRef == "" {
			return nil, fmt.Errorf("cloudflare-artifacts store %q requires auth.apiTokenRef", opts.StoreID)
		}
		apiTok, err := resolveSecret("OSF_CF_ARTIFACTS_API_TOKEN", st.Auth.APITokenRef)
		if err != nil {
			return nil, err
		}
		return &ResolvedStore{
			ID:     opts.StoreID,
			Type:   st.Type,
			Prefix: prefix,
			Store: &CloudflareArtifactsStore{
				StoreID:    opts.StoreID,
				AccountID:  st.AccountID,
				Namespace:  st.Namespace,
				Prefix:     strings.Trim(prefix, "/"),
				Branch:     st.EffectiveBranch(),
				APIToken:   apiTok,
				APIBaseURL: opts.CloudflareAPI,
				TTL:        ttl,
				HTTPClient: opts.HTTPClient,
				OnSecret:   opts.OnSecret,
			},
		}, nil

	default:
		return nil, fmt.Errorf("unsupported artifact store type %q", st.Type)
	}
}
