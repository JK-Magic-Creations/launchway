package secrets

import (
	"context"
	"errors"
	"fmt"
	"net"
	"regexp"
	"strings"
	"time"

	"github.com/jk-magic-creations/launchway-kernel/kernel/blob/sigv4"
	"github.com/jk-magic-creations/launchway-kernel/kernel/clock"
)

// A store of kind codecommit holds no secret. It makes the Git credential of one AWS CodeCommit repository, from the AWS role the
// Station runs as, at the moment of a clone: the key of a reference is the repository's name, so the Station's ceiling, which lists
// keys, says which repositories the role is used for. The credential is made only for that repository's address at the region's
// CodeCommit endpoint (or the one the store names, such as a VPC endpoint), because the user name carries the role's session token.

// AWSCredentials gives the credentials of the Station's AWS role, asked for again before they end.
type AWSCredentials func(context.Context) (sigv4.Credentials, error)

// Refusals of a codecommit store.
const (
	// ErrGitOnly means a codecommit store was asked for something other than the Git credential of a repository.
	ErrGitOnly Refusal = "secrets: a codecommit store gives the Git credential of a repository and nothing else"
	// ErrNotThatRepository means the address is not the CodeCommit repository the reference names.
	ErrNotThatRepository Refusal = "secrets: the address is not the CodeCommit repository the reference names, at this store's endpoint"
)

// awsRegion is the form of a region's name.
var awsRegion = regexp.MustCompile(`^[a-z]{2}(-[a-z]+)+-\d$`)

// awsDomain is where a region's services are: the China regions have their own.
func awsDomain(region string) string {
	if strings.HasPrefix(region, "cn-") {
		return ".amazonaws.com.cn"
	}
	return ".amazonaws.com"
}

// codeCommitName is what CodeCommit allows as a repository's name.
var codeCommitName = regexp.MustCompile(`^[A-Za-z0-9._-]{1,100}$`)

// gitSigner is a reader whose credential is made for one address at one moment.
type gitSigner interface {
	signGit(ctx context.Context, req Request) (user, password string, err error)
}

type codeCommit struct {
	region, host, port string
	credentials        AWSCredentials
	clock              clock.Clock
}

// newCodeCommit checks the region and the endpoint (host or host:port; empty is the region's public one).
func newCodeCommit(region, endpoint string, credentials AWSCredentials, clk clock.Clock) (*codeCommit, error) {
	if !awsRegion.MatchString(region) {
		return nil, errors.New("a store of kind codecommit needs a region such as us-east-2")
	}
	c := &codeCommit{region: region, host: "git-codecommit." + region + awsDomain(region), port: "443", credentials: credentials, clock: clk}
	if endpoint != "" {
		c.host = endpoint
		if host, port, err := net.SplitHostPort(endpoint); err == nil {
			c.host, c.port = host, port
		}
		if c.host == "" {
			return nil, errors.New("endpoint is a host or host:port")
		}
	}
	return c, nil
}

// Read refuses: there is no stored value.
func (*codeCommit) Read(context.Context, string, string) (string, error) { return "", ErrGitOnly }

// signGit is what "aws codecommit credential-helper get" computes: the user is the access key id, with "%" and the session token for a
// role's credentials; the password is the time and a signature over the method GIT, the repository's path and the host.
func (c *codeCommit) signGit(ctx context.Context, req Request) (string, string, error) {
	if req.Use != UseGit || req.Ref.Field != "" {
		return "", "", ErrGitOnly
	}
	name := req.Ref.Key
	if !codeCommitName.MatchString(name) || name == "." || name == ".." || req.Host != c.host || req.Port != c.port || req.Path != "/v1/repos/"+name {
		return "", "", ErrNotThatRepository
	}
	creds, err := c.credentials(ctx)
	if err != nil {
		return "", "", fmt.Errorf("%w: %w", ErrReaderUnavailable, err)
	}
	user, password := codeCommitCredential(creds, c.region, c.host, req.Path, c.clock.Now())
	return user, password, nil
}

func codeCommitCredential(creds sigv4.Credentials, region, host, path string, at time.Time) (user, password string) {
	ts := at.UTC().Format("20060102T150405")
	canonical := "GIT\n" + path + "\n\nhost:" + host + "\n\nhost\n"
	toSign := sigv4.Algorithm + "\n" + ts + "\n" + sigv4.Scope(ts[:8], region, "codecommit") + "\n" + sigv4.HexSHA256([]byte(canonical))
	user = creds.AccessKeyID
	if creds.SessionToken != "" {
		user += "%" + creds.SessionToken
	}
	return user, ts + "Z" + sigv4.Signing(creds.SecretAccessKey, ts[:8], region, "codecommit", toSign)
}
