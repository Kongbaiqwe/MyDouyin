package dy

import (
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"strings"
	"testing"
	"time"

	"douyin/internal/sign"
)

func TestShareRound4RecipientScan(t *testing.T) {
	node, err := exec.LookPath("node")
	if err != nil {
		t.Skip("Node.js is required to execute the share panel JavaScript fixture")
	}
	fixture, err := os.ReadFile("testdata/share_round4.js")
	if err != nil {
		t.Fatal(err)
	}
	cmd := exec.Command(node, "-")
	cmd.Stdin = strings.NewReader(strings.Replace(string(fixture), "/* SHARE_SCRIPT */", shareJS, 1))
	out, err := cmd.CombinedOutput()
	if err != nil {
		t.Fatalf("share round 4 fixture: %v\n%s", err, out)
	}
	t.Logf("\n%s", out)
}

func TestShareRound4QueuedSender(t *testing.T) {
	usePersistentTestConfig(t)
	for _, switchAccount := range []bool{false, true} {
		t.Run(fmt.Sprintf("switch=%v", switchAccount), func(t *testing.T) {
			a := []Cookie{{Name: "sessionid", Value: "A"}}
			b := []Cookie{{Name: "sessionid", Value: "B"}}
			web := &fakeWeb{replies: []string{`{"ok":true,"dry":true}`}, cookies: a}
			var friendSessions []string
			c := &Client{
				signer: sign.New(ua),
				web:    web,
				http: &http.Client{Transport: funcRT(func(r *http.Request) (*http.Response, error) {
					session, err := r.Cookie("sessionid")
					if err != nil {
						return nil, err
					}
					var body string
					switch r.URL.Path {
					case "/aweme/v1/web/user/profile/self/":
						body = fmt.Sprintf(`{"status_code":0,"user":{"sec_uid":%q}}`, session.Value)
					case "/aweme/v1/web/im/spotlight/relation/":
						friendSessions = append(friendSessions, session.Value)
						body = `{"status_code":0,"followings":[{"sec_uid":"recipient"}]}`
					default:
						return nil, fmt.Errorf("unexpected endpoint: %s", r.URL.Path)
					}
					return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(body))}, nil
				})},
			}
			initial := loginFromCookies(a)
			c.login.Store(&initial)

			writeGate.lock(true)
			done := make(chan error, 1)
			go func() { done <- c.ShareTo("A", Video{ID: "video"}, Sharee{ID: "recipient"}, true) }()
			deadline := time.Now().Add(5 * time.Second)
			for {
				writeGate.mu.Lock()
				waiting := writeGate.interactive > 0
				writeGate.mu.Unlock()
				if waiting {
					break
				}
				if time.Now().After(deadline) {
					writeGate.unlock()
					<-done
					t.Fatal("share did not queue at writeGate")
				}
				time.Sleep(time.Millisecond)
			}
			if switchAccount {
				next := loginFromCookies(b)
				c.login.Store(&next)
				web.cookies = b
			}
			writeGate.unlock()
			err := <-done
			t.Logf("friend preflight sessions=%v, WebView evals=%d, error=%v", friendSessions, len(web.scripts), err)
			if switchAccount {
				if err == nil || !strings.Contains(err.Error(), "分享账号已变更") || len(friendSessions) != 0 || len(web.scripts) != 0 {
					t.Fatal("queued share crossed accounts")
				}
			} else if err != nil || len(friendSessions) != 1 || friendSessions[0] != "A" || len(web.scripts) != 1 {
				t.Fatal("queued share did not execute under its original account")
			}
		})
	}
}
