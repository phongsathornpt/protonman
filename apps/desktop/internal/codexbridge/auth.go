package codexbridge

import (
	"context"
	"errors"
	"net/url"
	"os/exec"
	"runtime"
	"strings"
	"time"
)

const (
	authMethodChatGPT    = "chatgpt"
	authMethodDeviceCode = "chatgptDeviceCode"
)

func codexAuthMethods() []map[string]any {
	return []map[string]any{
		{
			"id":          authMethodChatGPT,
			"name":        "ChatGPT (Browser)",
			"type":        "agent",
			"description": "Sign in with your ChatGPT account in the browser",
		},
		{
			"id":          authMethodDeviceCode,
			"name":        "ChatGPT (Device code)",
			"type":        "agent",
			"description": "Sign in using a one-time verification code",
		},
	}
}

func (a *Adapter) handleAuthStatus(ctx context.Context) (any, error) {
	var resp struct {
		Account *struct {
			Type          string `json:"type"`
			Email         string `json:"email"`
			PlanType      string `json:"planType"`
			WorkspaceName string `json:"workspaceName"`
		} `json:"account"`
		RequiresOpenaiAuth bool `json:"requiresOpenaiAuth"`
	}
	if err := a.client.Call(ctx, "account/read", map[string]any{}, &resp); err != nil {
		return nil, err
	}
	if resp.Account == nil {
		if resp.RequiresOpenaiAuth {
			return map[string]any{"state": "unauthenticated"}, nil
		}
		return map[string]any{"state": "authenticated"}, nil
	}
	acct := map[string]any{
		"label": strings.TrimSpace(resp.Account.PlanType),
		"email": strings.TrimSpace(resp.Account.Email),
	}
	if ws := strings.TrimSpace(resp.Account.WorkspaceName); ws != "" {
		acct["organization"] = ws
	}
	if acct["label"] == "" {
		acct["label"] = strings.TrimSpace(resp.Account.Type)
	}
	return map[string]any{
		"state":    "authenticated",
		"accounts": []map[string]any{acct},
	}, nil
}

func (a *Adapter) handleAuthenticate(ctx context.Context, params any) error {
	var in struct {
		MethodID string `json:"methodId"`
	}
	if err := remarshal(params, &in); err != nil {
		return err
	}
	methodID := strings.TrimSpace(in.MethodID)
	if methodID != authMethodChatGPT && methodID != authMethodDeviceCode {
		return errors.New("unsupported Codex authentication method")
	}
	waiter := make(chan loginResult, 1)
	a.mu.Lock()
	if a.loginWaiter != nil {
		a.mu.Unlock()
		return errors.New("a Codex sign-in flow is already in progress")
	}
	a.loginWaiter = waiter
	a.loginID = ""
	a.mu.Unlock()

	clearLogin := func() {
		a.mu.Lock()
		if a.loginWaiter == waiter {
			a.loginWaiter = nil
			a.loginID = ""
		}
		a.mu.Unlock()
	}

	var resp struct {
		Type            string `json:"type"`
		LoginID         string `json:"loginId"`
		AuthURL         string `json:"authUrl"`
		VerificationURL string `json:"verificationUrl"`
		UserCode        string `json:"userCode"`
	}
	if err := a.client.Call(ctx, "account/login/start", map[string]any{"type": methodID}, &resp); err != nil {
		clearLogin()
		return err
	}
	if id := strings.TrimSpace(resp.LoginID); id != "" {
		a.mu.Lock()
		if a.loginWaiter == waiter {
			a.loginID = id
		}
		a.mu.Unlock()
	}
	targetURL := strings.TrimSpace(resp.AuthURL)
	if targetURL == "" {
		targetURL = strings.TrimSpace(resp.VerificationURL)
	}
	userCode := strings.TrimSpace(resp.UserCode)
	openedOK := false
	if targetURL != "" && isSafeHTTPURL(targetURL) {
		a.mu.Lock()
		opener := a.openBrowser
		a.mu.Unlock()
		if opener != nil && opener(targetURL) == nil {
			openedOK = true
		}
	}
	if progress := formatLoginProgress(methodID, targetURL, userCode, openedOK); progress != "" {
		a.emit("auth/status_update", map[string]any{"progress": progress})
	}

	select {
	case <-ctx.Done():
		if resp.LoginID != "" {
			cancelCtx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
			_ = a.client.Call(cancelCtx, "account/login/cancel", map[string]any{"loginId": resp.LoginID}, nil)
			cancel()
		}
		clearLogin()
		return ctx.Err()
	case <-a.client.Done():
		clearLogin()
		return errors.New("codex disconnected during sign-in")
	case res := <-waiter:
		clearLogin()
		if !res.success {
			msg := strings.TrimSpace(res.errMsg)
			if msg == "" {
				msg = "Codex sign-in failed"
			}
			return errors.New(msg)
		}
		return nil
	}
}

func (a *Adapter) handleLogout(ctx context.Context) error {
	return a.client.Call(ctx, "account/logout", map[string]any{}, nil)
}

func formatLoginProgress(methodID, targetURL, userCode string, browserOpened bool) string {
	if methodID == authMethodDeviceCode && userCode != "" {
		if targetURL != "" {
			return "Enter code " + userCode + " at " + targetURL
		}
		return "Enter verification code: " + userCode
	}
	if targetURL != "" {
		if browserOpened {
			return "Complete sign-in in your browser: " + targetURL
		}
		return "Open in your browser to sign in: " + targetURL
	}
	return ""
}

func isSafeHTTPURL(raw string) bool {
	u, err := url.ParseRequestURI(strings.TrimSpace(raw))
	if err != nil || u.Host == "" {
		return false
	}
	scheme := strings.ToLower(u.Scheme)
	return scheme == "https" || scheme == "http"
}

func openExternalURL(rawURL string) error {
	if !isSafeHTTPURL(rawURL) {
		return errors.New("invalid auth URL")
	}
	var cmd *exec.Cmd
	switch runtime.GOOS {
	case "darwin":
		cmd = exec.Command("open", rawURL)
	case "windows":
		cmd = exec.Command("rundll32", "url.dll,FileProtocolHandler", rawURL)
	default:
		cmd = exec.Command("xdg-open", rawURL)
	}
	return cmd.Start()
}
