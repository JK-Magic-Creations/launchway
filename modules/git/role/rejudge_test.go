package role

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"net/netip"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/google/uuid"
)

const nowRefused = "the rule was made while the pack was on its way"

// heldJudge allows a push until it is told to refuse, and says when it was asked for the first time.
type heldJudge struct {
	refuses atomic.Bool
	asks    atomic.Int32
	asked   chan struct{}
}

func (j *heldJudge) judge(context.Context, Push) (Plan, error) {
	if j.asks.Add(1) == 1 {
		close(j.asked)
	}
	if j.refuses.Load() {
		return Plan{}, &Refusal{Message: nowRefused}
	}
	return Plan{}, nil
}

// pushWorld is a repository with one commit to push, and a judge.
func pushWorld(t *testing.T) (h *harness, org, repo uuid.UUID, j *heldJudge, body []byte) {
	t.Helper()
	h = newHarness(t)
	org, repo = newID(t), newID(t)
	h.repository(org, repo, "main", policy{writers: people("alice", "")})
	c := h.client("")
	work := c.workdir("unused")
	id := c.commit(work, "a.txt", "one\n", "first")
	j = &heldJudge{asked: make(chan struct{})}
	h.judging(j.judge)
	return h, org, repo, j, pushBody(t, c, work, pushCommand{strings.Repeat("0", 40), id, "refs/heads/main", "report-status side-band-64k"})
}

// A push whose pack comes slowly is held to what its sender may do and to the rules as they are while it comes, over HTTPS and over SSH: once
// the judge would refuse it, it is ended in the judge's words and no ref moves, though the first judgement allowed it.
func TestAPushIsJudgedAgainWhileItsPackComesIn(t *testing.T) {
	t.Run("HTTPS", func(t *testing.T) {
		h, org, repo, j, body := pushWorld(t)
		conn := dialRaw(t, h)
		conn.head(t, "POST /"+org.String()+"/"+repo.String()+".git/git-receive-pack HTTP/1.1", pushHeader("alice", map[string]string{"Host": "x", "Content-Length": strconv.Itoa(len(body))}))
		conn.write(t, body[:len(body)-10])
		<-j.asked
		j.refuses.Store(true)
		if seen := h.observedAfter(t, 1, 10*time.Second); seen[0].Outcome != OutcomeRefused {
			t.Errorf("the push was observed as %+v", seen[0])
		}
		if refs := h.refsOf(t, org, repo); refs != "" {
			t.Errorf("a ref moved: %s", refs)
		}
	})
	t.Run("SSH", func(t *testing.T) {
		h, org, repo, j, body := pushWorld(t)
		in, client := io.Pipe()
		sent := make(chan error, 1)
		go func() {
			_, err := client.Write(body[:len(body)-10]) // and then the client says nothing more
			sent <- err
		}()
		var out bytes.Buffer
		said := &channelErr{}
		ended := make(chan int, 1)
		go func() {
			ended <- h.srv.ServeSSH(t.Context(), SSHRequest{Service: "git-receive-pack", Organization: org, Repository: repo, Client: netip.MustParseAddr("192.0.2.7"),
				In: in, Out: &out, Err: said, Interrupt: func() {
					said.closed.Store(true)
					if err := in.Close(); err != nil {
						t.Errorf("end the client's input: %v", err)
					}
				}})
		}()
		<-j.asked
		j.refuses.Store(true)
		ctx, done := context.WithTimeout(t.Context(), 10*time.Second)
		defer done()
		select {
		case code := <-ended:
			if code != 1 || !strings.Contains(said.String()+out.String(), nowRefused) {
				t.Errorf("the push ended with %d: %q %q", code, said.String(), out.String())
			}
		case <-ctx.Done():
			t.Error("the push was not ended")
		}
		if err := <-sent; err != nil {
			t.Errorf("the client: %v", err)
		}
		if refs := h.refsOf(t, org, repo); refs != "" {
			t.Errorf("a ref moved: %s", refs)
		}
	})
}

// channelErr is the way to the person at a secure shell, which is closed with the channel when the command is interrupted.
type channelErr struct {
	bytes.Buffer
	closed atomic.Bool
}

func (c *channelErr) Write(p []byte) (int, error) {
	if c.closed.Load() {
		return 0, io.EOF
	}
	return c.Buffer.Write(p)
}

// Right before Git is given a push it is judged once more, however fast it came, over both doors.
func TestAPushIsJudgedOnceMoreRightBeforeGitStarts(t *testing.T) {
	for name, push := range map[string]func(h *harness, org, repo uuid.UUID, body []byte) string{
		"HTTPS": func(h *harness, org, repo uuid.UUID, body []byte) string {
			status, answer, err := h.try(t, "POST", h.url(org, repo)+"/git-receive-pack", pushHeader("alice", nil), bytes.NewReader(body))
			if err != nil || status != http.StatusOK {
				t.Errorf("the answer: %d %v", status, err)
			}
			return answer
		},
		"SSH": func(h *harness, org, repo uuid.UUID, body []byte) string {
			_, out, said := h.sshRun("git-receive-pack", org, repo, "", body)
			return out + said
		},
	} {
		h, org, repo, _, body := pushWorld(t)
		asks := 0
		h.judging(func(context.Context, Push) (Plan, error) {
			if asks++; asks > 1 {
				return Plan{}, &Refusal{Message: nowRefused}
			}
			return Plan{}, nil
		})
		if answer := push(h, org, repo, body); !strings.Contains(answer, nowRefused) {
			t.Errorf("%s: the answer is %q", name, answer)
		}
		if refs := h.refsOf(t, org, repo); refs != "" || asks != 2 {
			t.Errorf("%s: asked %d times, and the refs are %q", name, asks, refs)
		}
	}
}
