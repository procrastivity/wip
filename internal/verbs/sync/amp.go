package sync

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os/exec"
	"strings"
	"sync"
	"time"
)

// Amp proofs and exchanged Wip tokens live only in this process, never in the
// registry or an Orb setup snapshot. Runtime identity is obtained on demand.
func ampProof(ctx context.Context, audience string) (string, error) {
	ctx, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	raw, err := exec.CommandContext(ctx, "amp", "orb", "id-token", "--audience", audience).Output()
	if err != nil {
		return "", fmt.Errorf("sync: could not obtain Amp workload identity; install the Amp CLI and run inside a runtime Orb (not project setup)")
	}
	proof := strings.TrimSpace(string(raw))
	if proof == "" || strings.ContainsAny(proof, " \t\r\n") {
		return "", fmt.Errorf("sync: Amp returned an invalid workload proof")
	}
	return proof, nil
}

func ampOrigin(server string) error {
	u, err := url.Parse(server)
	if err != nil {
		return fmt.Errorf("sync: invalid Amp connection origin")
	}
	ip := net.ParseIP(u.Hostname())
	loopback := u.Hostname() == "localhost" || ip != nil && ip.IsLoopback()
	if u.Scheme != "https" && (u.Scheme != "http" || !loopback) {
		return fmt.Errorf("sync: Amp proofs require HTTPS (HTTP loopback is only for disposable testing)")
	}
	return nil
}

func ampRequest(ctx context.Context, c credentials, path string, output any) error {
	proof, err := ampProof(ctx, c.Audience)
	if err != nil {
		return err
	}
	err = newAPI(c.Server, proof).request(ctx, "POST", path, nil, output)
	var status *httpStatusError
	if errors.As(err, &status) && (status.status == 404 || status.status == 405) {
		return fmt.Errorf("sync: server does not support Amp authentication; update Wip Cloud")
	}
	if err != nil && status == nil {
		// Decoder errors (notably malformed timestamps) can quote response
		// values. Never expose a proof/token-bearing response as diagnostics.
		return fmt.Errorf("sync: Amp request failed or returned an invalid response on %s", path)
	}
	return err
}

func exchangeAmp(ctx context.Context, c credentials) (credentials, time.Time, error) {
	var issued struct {
		Token     string    `json:"token"`
		TokenType string    `json:"token_type"`
		ExpiresAt time.Time `json:"expires_at"`
	}
	if err := ampRequest(ctx, c, "/api/amp/token", &issued); err != nil {
		var status *httpStatusError
		if errors.As(err, &status) && status.status == 403 {
			if status.ampDenial != "" {
				return c, time.Time{}, fmt.Errorf("sync: %s Explicitly run sync login --auth amp --link to request browser approval: %w", status.ampDenial, err)
			}
			return c, time.Time{}, fmt.Errorf("sync: Amp token exchange was forbidden; the response does not establish the cause (the server or an upstream proxy may have denied the request): %w", err)
		}
		return c, time.Time{}, err
	}
	next := c
	next.Token = issued.Token
	if issued.Token == "" {
		return c, time.Time{}, fmt.Errorf("sync: Amp exchange returned no temporary token")
	}
	if issued.TokenType != "Bearer" || !issued.ExpiresAt.After(time.Now()) {
		return c, time.Time{}, cleanupLogin(ctx, next, fmt.Errorf("sync: Amp exchange returned invalid temporary-token metadata"))
	}
	if err := next.identify(ctx); err != nil {
		return c, time.Time{}, cleanupLogin(ctx, next, err)
	}
	return next, issued.ExpiresAt, nil
}

func linkAmp(ctx context.Context, c credentials, prompt io.Writer) error {
	var link struct {
		ID     string    `json:"request_id"`
		Code   string    `json:"comparison_code"`
		URL    string    `json:"approval_url"`
		Expiry time.Time `json:"expires_at"`
	}
	if err := ampRequest(ctx, c, "/api/amp/link-requests", &link); err != nil {
		return err
	}
	if !destinationID(link.ID) || link.Code == "" || strings.ContainsAny(link.Code, "\r\n\x1b") ||
		link.URL != c.Server+"/account/connections/amp/authorize/"+url.PathEscape(link.ID) || !link.Expiry.After(time.Now()) {
		return fmt.Errorf("sync: invalid Amp linking response; no approval URL will be opened")
	}
	_, _ = fmt.Fprintf(prompt, "Open in your trusted browser: %s\nCompare code: %s\nReview BOTH identities and account-wide access before approving. Sign-in alone does not approve.\n", link.URL, link.Code)
	ctx, cancel := context.WithDeadline(ctx, link.Expiry)
	defer cancel()
	for {
		var state struct {
			Status string `json:"status"`
		}
		if err := ampRequest(ctx, c, "/api/amp/link-requests/"+url.PathEscape(link.ID)+"/status", &state); err != nil {
			return err
		}
		switch state.Status {
		case "approved":
			return nil
		case "pending":
		case "denied", "expired":
			return fmt.Errorf("sync: Amp linking %s; no connection enabled", state.Status)
		default:
			return fmt.Errorf("sync: unexpected Amp linking status")
		}
		timer := time.NewTimer(2 * time.Second)
		select {
		case <-ctx.Done():
			timer.Stop()
			return fmt.Errorf("sync: Amp linking expired or cancelled; no connection enabled")
		case <-timer.C:
		}
	}
}

func loginAmp(ctx context.Context, name, server, audience string, link bool, prompt io.Writer) error {
	if err := checkResetPending(name); err != nil {
		return err
	}
	if err := ampOrigin(server); err != nil {
		return err
	}
	if strings.TrimSpace(audience) == "" {
		return fmt.Errorf("sync: --audience must exactly match Wip Cloud's AMP_OIDC_AUDIENCE")
	}
	r, err := loadRegistry()
	if err != nil {
		return err
	}
	before := r.Connections[name]
	if before.Server != "" && before.Server != server {
		return fmt.Errorf("sync: connection origin is immutable")
	}
	if before.available() {
		return fmt.Errorf("sync: log out before replacing existing credentials")
	}
	var session [16]byte
	if _, err := rand.Read(session[:]); err != nil {
		return err
	}
	next := credentials{Server: server, Account: before.Account, Provider: "amp", Audience: audience, Session: hex.EncodeToString(session[:])}
	if link {
		if err := linkAmp(ctx, next, prompt); err != nil {
			return err
		}
	}
	issued, _, err := exchangeAmp(ctx, next)
	if err != nil {
		return err
	}
	// Login pins the verified Wip account, not a cached token. Revoke the
	// verification credential immediately; online commands mint their own.
	if err := newAPI(server, issued.Token).request(ctx, "DELETE", "/api/token", nil, nil); err != nil {
		return fmt.Errorf("sync: login verification token cleanup failed; connection not enabled")
	}
	next.Account = issued.Account
	return replaceConnection(name, before, next)
}

type ampTransport struct {
	mu      sync.Mutex
	name    string
	saved   credentials
	token   string
	expires time.Time
}

func (t *ampTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	forwarded := false
	defer func() {
		if !forwarded && req.Body != nil {
			_ = req.Body.Close()
		}
	}()
	// Recheck every request, including blob transport and cached-token use.
	// A local logout/forget must stop an already-running pass from renewing.
	current, err := loadConnection(t.name, t.saved.Server)
	if err != nil {
		return nil, err
	}
	if current != t.saved {
		return nil, fmt.Errorf("sync: Amp connection changed; restart with the current connection")
	}
	if req.URL.Scheme+"://"+req.URL.Host != t.saved.Server {
		return nil, fmt.Errorf("sync: refusing to send Amp credentials to another origin")
	}
	if t.token == "" || !time.Now().Add(30*time.Second).Before(t.expires) {
		next, expiry, err := exchangeAmp(req.Context(), t.saved)
		if err != nil {
			return nil, err
		}
		// Exchange may have overlapped logout or replacement.
		current, err = loadConnection(t.name, t.saved.Server)
		if err != nil || current != t.saved {
			return nil, cleanupLogin(req.Context(), next, fmt.Errorf("sync: Amp connection changed during renewal"))
		}
		t.token, t.expires = next.Token, expiry
	}
	clone := req.Clone(req.Context())
	clone.Header.Set("Authorization", "Bearer "+t.token)
	forwarded = true // The underlying RoundTripper now owns closing the body.
	resp, err := http.DefaultTransport.RoundTrip(clone)
	if resp != nil && resp.StatusCode == http.StatusUnauthorized {
		t.token = ""
	}
	// No automatic request replay, even on 401 or an unknown network outcome.
	return resp, err
}
