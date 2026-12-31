package connector

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"runtime"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/google/uuid"
)

const (
	FeishuStateConnected    = "connected"
	FeishuStateLoggedOut    = "logged_out"
	FeishuStateNotInstalled = "not_installed"

	FeishuInstallCommand = "npx @larksuite/cli@latest install"

	defaultStatusTimeout = 12 * time.Second
	defaultLoginTimeout  = 20 * time.Second
	defaultLogoutTimeout = 15 * time.Second
	defaultPollTimeout   = 5 * time.Minute
	defaultAPITimeout    = 30 * time.Second
	defaultFetchTimeout  = 45 * time.Second
)

// ErrCLINotInstalled indicates lark-cli could not be located on the host.
var ErrCLINotInstalled = errors.New("未检测到本机 lark-cli，请先安装后再重试")

// CLIRunner abstracts lark-cli discovery and subprocess invocation for testability.
type CLIRunner interface {
	LookPath() (string, error)
	Run(ctx context.Context, binPath string, args ...string) (stdout []byte, stderr []byte, err error)
}

// ExecCLIRunner invokes the real local lark-cli binary using exec.CommandContext.
type ExecCLIRunner struct{}

// LookPath searches standard PATH plus macOS/Linux/Node version-manager locations.
func (ExecCLIRunner) LookPath() (string, error) {
	if p, err := exec.LookPath("lark-cli"); err == nil && p != "" {
		return p, nil
	}

	candidates := candidateCLIDirs()
	binNames := []string{"lark-cli"}
	if runtime.GOOS == "windows" {
		binNames = []string{"lark-cli.exe", "lark-cli.cmd", "lark-cli.bat", "lark-cli"}
	}

	for _, dir := range candidates {
		for _, name := range binNames {
			full := filepath.Join(dir, name)
			info, err := os.Stat(full)
			if err != nil || info.IsDir() {
				continue
			}
			if runtime.GOOS != "windows" && info.Mode()&0o111 == 0 {
				continue
			}
			return full, nil
		}
	}
	return "", ErrCLINotInstalled
}

func candidateCLIDirs() []string {
	home, _ := os.UserHomeDir()
	seen := make(map[string]struct{})
	var dirs []string
	add := func(d string) {
		d = strings.TrimSpace(d)
		if d == "" {
			return
		}
		if _, ok := seen[d]; ok {
			return
		}
		seen[d] = struct{}{}
		dirs = append(dirs, d)
	}

	// Well-known macOS / Linux / local user bin locations.
	add("/opt/homebrew/bin")
	add("/usr/local/bin")
	if home != "" {
		add(filepath.Join(home, ".local", "bin"))
		add(filepath.Join(home, ".npm-global", "bin"))
		add(filepath.Join(home, ".volta", "bin"))
		add(filepath.Join(home, ".asdf", "shims"))

		// Scan ~/.nvm/versions/node/*/bin (newest version first).
		nvmGlob := filepath.Join(home, ".nvm", "versions", "node", "*", "bin")
		if matches, err := filepath.Glob(nvmGlob); err == nil && len(matches) > 0 {
			sort.Sort(sort.Reverse(sort.StringSlice(matches)))
			for _, m := range matches {
				add(m)
			}
		}
	}
	if runtime.GOOS == "windows" {
		if appData := os.Getenv("APPDATA"); appData != "" {
			add(filepath.Join(appData, "npm"))
		}
	}

	for _, p := range filepath.SplitList(os.Getenv("PATH")) {
		add(p)
	}
	return dirs
}

// Run executes binPath with args bound to ctx, suppressing update/skill notifier clutter.
func (ExecCLIRunner) Run(ctx context.Context, binPath string, args ...string) ([]byte, []byte, error) {
	cmd := exec.CommandContext(ctx, binPath, args...)
	cmd.Env = buildEnhancedCLIEnv(binPath)
	var stdout, stderr bytes.Buffer
	cmd.Stdout = &stdout
	cmd.Stderr = &stderr
	err := cmd.Run()
	return stdout.Bytes(), stderr.Bytes(), err
}

func buildEnhancedCLIEnv(binPath string) []string {
	env := os.Environ()
	extraDirs := append([]string{filepath.Dir(binPath)}, candidateCLIDirs()...)
	pathVal := strings.Join(extraDirs, string(os.PathListSeparator))

	out := make([]string, 0, len(env)+3)
	replacedPath := false
	for _, kv := range env {
		if strings.HasPrefix(kv, "PATH=") {
			out = append(out, "PATH="+pathVal)
			replacedPath = true
			continue
		}
		if strings.HasPrefix(kv, "LARKSUITE_CLI_NO_UPDATE_NOTIFIER=") ||
			strings.HasPrefix(kv, "LARKSUITE_CLI_NO_SKILLS_NOTIFIER=") {
			continue
		}
		out = append(out, kv)
	}
	if !replacedPath {
		out = append(out, "PATH="+pathVal)
	}
	out = append(out,
		"LARKSUITE_CLI_NO_UPDATE_NOTIFIER=1",
		"LARKSUITE_CLI_NO_SKILLS_NOTIFIER=1",
	)
	return out
}

// FeishuLoginSession tracks an in-flight official browser OAuth device flow.
type FeishuLoginSession struct {
	SessionID  string    `json:"session_id"`
	Status     string    `json:"status"` // pending | completed | failed | expired
	AuthURL    string    `json:"auth_url"`
	UserCode   string    `json:"user_code,omitempty"`
	DeviceCode string    `json:"-"`
	Message    string    `json:"message,omitempty"`
	ExpiresAt  time.Time `json:"expires_at"`
	CreatedAt  time.Time `json:"created_at"`
}

// FeishuStatus reports local lark-cli installation, login state, account, and missing scopes.
type FeishuStatus struct {
	State          string              `json:"state"` // connected | logged_out | not_installed
	Installed      bool                `json:"installed"`
	LoggedIn       bool                `json:"logged_in"`
	CLIPath        string              `json:"cli_path,omitempty"`
	AppID          string              `json:"app_id,omitempty"`
	Brand          string              `json:"brand,omitempty"`
	AccountName    string              `json:"account_name,omitempty"`
	OpenID         string              `json:"open_id,omitempty"`
	TokenStatus    string              `json:"token_status,omitempty"`
	MissingScopes  []string            `json:"missing_scopes,omitempty"`
	InstallCommand string              `json:"install_command,omitempty"`
	LoginSession   *FeishuLoginSession `json:"login_session,omitempty"`
	Error          string              `json:"error,omitempty"`
}

// FeishuClient wraps local lark-cli commands for auth, wiki browsing, search, and document fetching.
type FeishuClient struct {
	runner CLIRunner

	baseCtx    context.Context
	cancelBase context.CancelFunc

	mu          sync.Mutex
	sessions    map[string]*FeishuLoginSession
	latestLogin string
}

// NewFeishuClient constructs a FeishuClient with an optional custom CLIRunner (nil uses ExecCLIRunner).
func NewFeishuClient(runner CLIRunner) *FeishuClient {
	if runner == nil {
		runner = ExecCLIRunner{}
	}
	baseCtx, cancel := context.WithCancel(context.Background())
	return &FeishuClient{
		runner:     runner,
		baseCtx:    baseCtx,
		cancelBase: cancel,
		sessions:   make(map[string]*FeishuLoginSession),
	}
}

// Close stops any background login polling goroutines.
func (c *FeishuClient) Close() {
	if c == nil {
		return
	}
	c.cancelBase()
}

func (c *FeishuClient) runCLI(ctx context.Context, timeout time.Duration, args ...string) ([]byte, []byte, error) {
	binPath, err := c.runner.LookPath()
	if err != nil {
		return nil, nil, ErrCLINotInstalled
	}
	runCtx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	return c.runner.Run(runCtx, binPath, args...)
}

// Status checks lark-cli installation, user login state, account identity, and readonly scopes.
func (c *FeishuClient) Status(ctx context.Context) FeishuStatus {
	binPath, err := c.runner.LookPath()
	if err != nil {
		return FeishuStatus{
			State:          FeishuStateNotInstalled,
			Installed:      false,
			LoggedIn:       false,
			InstallCommand: FeishuInstallCommand,
		}
	}

	runCtx, cancel := context.WithTimeout(ctx, defaultStatusTimeout)
	defer cancel()

	stdout, stderr, runErr := c.runner.Run(runCtx, binPath, "auth", "status", "--json")
	status := parseAuthStatusOutput(stdout, stderr, runErr, binPath)

	c.mu.Lock()
	if c.latestLogin != "" {
		if sess, ok := c.sessions[c.latestLogin]; ok {
			if status.LoggedIn && sess.Status == "pending" {
				sess.Status = "completed"
			} else if sess.Status == "pending" && !sess.ExpiresAt.IsZero() && time.Now().After(sess.ExpiresAt) {
				sess.Status = "expired"
			}
			cp := *sess
			status.LoginSession = &cp
		}
	}
	c.mu.Unlock()

	return status
}

// GetLoginSession returns the tracked session by ID (or nil if unknown).
func (c *FeishuClient) GetLoginSession(sessionID string) *FeishuLoginSession {
	c.mu.Lock()
	defer c.mu.Unlock()
	sess, ok := c.sessions[sessionID]
	if !ok {
		return nil
	}
	if sess.Status == "pending" && !sess.ExpiresAt.IsZero() && time.Now().After(sess.ExpiresAt) {
		sess.Status = "expired"
	}
	cp := *sess
	return &cp
}

// StartLogin initiates official Feishu browser authorization via `lark-cli auth login --recommend`
// and starts a background device-code poller so frontend polling detects completion automatically.
func (c *FeishuClient) StartLogin(ctx context.Context) (*FeishuLoginSession, error) {
	binPath, err := c.runner.LookPath()
	if err != nil {
		return nil, ErrCLINotInstalled
	}

	runCtx, cancel := context.WithTimeout(ctx, defaultLoginTimeout)
	defer cancel()

	stdout, stderr, runErr := c.runner.Run(runCtx, binPath, "auth", "login", "--recommend", "--no-wait", "--json")
	if runErr != nil && len(bytes.TrimSpace(stdout)) == 0 {
		return nil, wrapFeishuCLIError(stdout, stderr, runErr)
	}

	authURL, userCode, deviceCode, expiresIn, parseErr := parseLoginStartOutput(stdout, stderr)
	if parseErr != nil {
		if runErr != nil {
			return nil, wrapFeishuCLIError(stdout, stderr, runErr)
		}
		return nil, parseErr
	}

	if expiresIn <= 0 {
		expiresIn = int(defaultPollTimeout.Seconds())
	}
	now := time.Now().UTC()
	sess := &FeishuLoginSession{
		SessionID:  uuid.NewString(),
		Status:     "pending",
		AuthURL:    authURL,
		UserCode:   userCode,
		DeviceCode: deviceCode,
		ExpiresAt:  now.Add(time.Duration(expiresIn) * time.Second),
		CreatedAt:  now,
	}

	c.mu.Lock()
	c.pruneOldSessionsLocked(now)
	c.sessions[sess.SessionID] = sess
	c.latestLogin = sess.SessionID
	c.mu.Unlock()

	if deviceCode != "" {
		go c.pollDeviceLogin(binPath, sess.SessionID, deviceCode, time.Duration(expiresIn)*time.Second)
	}

	cp := *sess
	return &cp, nil
}

func (c *FeishuClient) pollDeviceLogin(binPath, sessionID, deviceCode string, timeout time.Duration) {
	if timeout <= 0 || timeout > defaultPollTimeout {
		timeout = defaultPollTimeout
	}
	pollCtx, cancel := context.WithTimeout(c.baseCtx, timeout)
	defer cancel()

	stdout, stderr, err := c.runner.Run(pollCtx, binPath, "auth", "login", "--device-code", deviceCode, "--json")

	c.mu.Lock()
	defer c.mu.Unlock()
	sess, ok := c.sessions[sessionID]
	if !ok || sess.Status != "pending" {
		return
	}
	if err != nil {
		if errors.Is(pollCtx.Err(), context.DeadlineExceeded) {
			sess.Status = "expired"
			sess.Message = "授权链接已过期，请重新发起登录"
		} else if errors.Is(pollCtx.Err(), context.Canceled) {
			sess.Status = "failed"
			sess.Message = "授权流程已取消"
		} else {
			sess.Status = "failed"
			sess.Message = wrapFeishuCLIError(stdout, stderr, err).Error()
		}
		return
	}
	sess.Status = "completed"
	sess.Message = "授权登录成功"
}

func (c *FeishuClient) pruneOldSessionsLocked(now time.Time) {
	for id, s := range c.sessions {
		if now.Sub(s.CreatedAt) > 15*time.Minute && id != c.latestLogin {
			delete(c.sessions, id)
		}
	}
}

// Logout clears the local lark-cli user session via `lark-cli auth logout`.
func (c *FeishuClient) Logout(ctx context.Context) error {
	stdout, stderr, err := c.runCLI(ctx, defaultLogoutTimeout, "auth", "logout", "--json")
	if err != nil {
		return wrapFeishuCLIError(stdout, stderr, err)
	}
	c.mu.Lock()
	c.sessions = make(map[string]*FeishuLoginSession)
	c.latestLogin = ""
	c.mu.Unlock()
	return nil
}

// ==================== Output Parsers & Scope Diagnostics ====================

type authStatusJSON struct {
	AppID      string `json:"appId"`
	AppIDSnake string `json:"app_id"`
	Brand      string `json:"brand"`
	Identity   string `json:"identity"`
	LoggedIn   *bool  `json:"logged_in"`
	UserName   string `json:"user_name"`
	OpenID     string `json:"open_id"`
	Identities struct {
		User struct {
			Status      string `json:"status"`
			Available   bool   `json:"available"`
			Message     string `json:"message"`
			OpenID      string `json:"openId"`
			OpenIDSnake string `json:"open_id"`
			UserName    string `json:"userName"`
			UserSnake   string `json:"user_name"`
			TokenStatus string `json:"tokenStatus"`
			Scope       string `json:"scope"`
		} `json:"user"`
	} `json:"identities"`
}

func parseAuthStatusOutput(stdout, stderr []byte, runErr error, binPath string) FeishuStatus {
	res := FeishuStatus{
		State:     FeishuStateLoggedOut,
		Installed: true,
		LoggedIn:  false,
		CLIPath:   binPath,
	}

	payload := extractJSONPayload(stdout)
	if len(payload) == 0 {
		payload = extractJSONPayload(stderr)
	}
	if len(payload) > 0 {
		var parsed authStatusJSON
		if err := json.Unmarshal(payload, &parsed); err == nil {
			res.AppID = firstNonEmpty(parsed.AppID, parsed.AppIDSnake)
			res.Brand = parsed.Brand
			u := parsed.Identities.User
			res.AccountName = firstNonEmpty(u.UserName, u.UserSnake, parsed.UserName)
			res.OpenID = firstNonEmpty(u.OpenID, u.OpenIDSnake, parsed.OpenID)
			res.TokenStatus = firstNonEmpty(u.TokenStatus, u.Status)

			userStatus := strings.ToLower(strings.TrimSpace(u.Status))
			isLoggedIn := false
			if parsed.LoggedIn != nil {
				isLoggedIn = *parsed.LoggedIn
			} else if u.Available && (userStatus == "ready" || userStatus == "needs_refresh" || userStatus == "valid" || userStatus == "ok") {
				isLoggedIn = true
			} else if res.OpenID != "" && userStatus != "not_logged_in" && userStatus != "logged_out" && userStatus != "expired" && userStatus != "revoked" {
				isLoggedIn = true
			}

			if isLoggedIn {
				res.LoggedIn = true
				res.State = FeishuStateConnected
				res.MissingScopes = checkMissingReadonlyScopes(u.Scope)
				return res
			}
			return res
		}
	}

	if runErr != nil {
		// CLI exists, check if stderr/stdout indicates unconfigured/not-logged-in vs unexpected error.
		combined := strings.ToLower(string(stdout) + "\n" + string(stderr))
		if strings.Contains(combined, "not logged in") ||
			strings.Contains(combined, "no user") ||
			strings.Contains(combined, "unauthenticated") ||
			strings.Contains(combined, "not configured") {
			return res
		}
		res.Error = wrapFeishuCLIError(stdout, stderr, runErr).Error()
	}
	return res
}

var (
	urlExtractRe      = regexp.MustCompile(`https?://[^\s"'<>]+`)
	userCodeExtractRe = regexp.MustCompile(`(?i)(?:user[_ -]?code|code)\s*[:=]\s*([A-Z0-9]{4,}(?:-[A-Z0-9]{3,})?)`)
)

func parseLoginStartOutput(stdout, stderr []byte) (authURL, userCode, deviceCode string, expiresIn int, err error) {
	payload := extractJSONPayload(stdout)
	if len(payload) == 0 {
		payload = extractJSONPayload(stderr)
	}
	if len(payload) > 0 {
		var raw map[string]any
		if uErr := json.Unmarshal(payload, &raw); uErr == nil {
			// Support both top-level fields and nested data object.
			obj := raw
			if nested, ok := raw["data"].(map[string]any); ok {
				obj = nested
			}
			authURL = firstMapString(obj,
				"verification_uri_complete",
				"verification_url_complete",
				"verification_url",
				"verification_uri",
				"auth_url",
				"url",
			)
			userCode = firstMapString(obj, "user_code", "userCode", "code")
			deviceCode = firstMapString(obj, "device_code", "deviceCode")
			expiresIn = firstMapInt(obj, "expires_in", "expiresIn")
			if authURL != "" {
				return authURL, userCode, deviceCode, expiresIn, nil
			}
		}
	}

	// Plain-text fallback when CLI prints the URL directly.
	combined := string(stdout) + "\n" + string(stderr)
	if m := urlExtractRe.FindString(combined); m != "" {
		authURL = strings.TrimRight(m, ".,;)")
		if cm := userCodeExtractRe.FindStringSubmatch(combined); len(cm) > 1 {
			userCode = cm[1]
		}
		return authURL, userCode, "", 300, nil
	}

	return "", "", "", 0, errors.New("未能从 lark-cli 输出中解析到飞书授权链接")
}

// checkMissingReadonlyScopes verifies that granted user scopes cover the 4 readonly capabilities
// (accepting both legacy broad scopes and lark-cli v1 granular scopes).
func checkMissingReadonlyScopes(scopeStr string) []string {
	scopeStr = strings.TrimSpace(scopeStr)
	if scopeStr == "" {
		return nil
	}
	granted := make(map[string]struct{})
	for _, s := range strings.Fields(scopeStr) {
		granted[s] = struct{}{}
	}
	hasAny := func(options ...string) bool {
		for _, opt := range options {
			if _, ok := granted[opt]; ok {
				return true
			}
		}
		return false
	}

	var missing []string
	if !hasAny("wiki:wiki:readonly", "wiki:wiki", "wiki:space:read", "wiki:node:read") {
		missing = append(missing, "wiki:wiki:readonly")
	}
	if !hasAny("docx:document:readonly", "docx:document", "docs:document.content:read") {
		missing = append(missing, "docx:document:readonly")
	}
	if !hasAny("drive:drive:readonly", "drive:drive", "drive:drive.metadata:readonly", "drive:file:download", "docs:document.media:download") {
		missing = append(missing, "drive:drive:readonly")
	}
	if !hasAny("search:docs:read") {
		missing = append(missing, "search:docs:read")
	}
	return missing
}

// extractJSONPayload locates the first JSON object or array in CLI output (stripping
// human-readable prefix lines such as "Found 2 node(s)" emitted by some lark-cli commands).
func extractJSONPayload(raw []byte) []byte {
	trimmed := bytes.TrimSpace(raw)
	if len(trimmed) == 0 {
		return nil
	}
	if json.Valid(trimmed) {
		return trimmed
	}
	for i := 0; i < len(trimmed); i++ {
		if trimmed[i] != '{' && trimmed[i] != '[' {
			continue
		}
		cand := trimmed[i:]
		var v any
		dec := json.NewDecoder(bytes.NewReader(cand))
		if err := dec.Decode(&v); err == nil {
			end := int(dec.InputOffset())
			if end > 0 && end <= len(cand) {
				slice := bytes.TrimSpace(cand[:end])
				if json.Valid(slice) {
					return slice
				}
			}
		}
	}
	return nil
}

type cliErrorEnvelope struct {
	OK    *bool `json:"ok"`
	Error *struct {
		Type                 string   `json:"type"`
		Code                 int      `json:"code"`
		Message              string   `json:"message"`
		Hint                 string   `json:"hint"`
		ConsoleURL           string   `json:"console_url"`
		PermissionViolations []string `json:"permission_violations"`
	} `json:"error"`
}

func wrapFeishuCLIError(stdout, stderr []byte, err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return errors.New("调用本机 lark-cli 超时，请检查网络连接后重试")
	}

	// Check structured JSON error from lark-cli.
	for _, buf := range [][]byte{stdout, stderr} {
		payload := extractJSONPayload(buf)
		if len(payload) == 0 {
			continue
		}
		var env cliErrorEnvelope
		if uErr := json.Unmarshal(payload, &env); uErr == nil && env.Error != nil && env.Error.Message != "" {
			msg := env.Error.Message
			lower := strings.ToLower(msg + " " + env.Error.Hint)
			isScopeErr := env.Error.Code == 99991672 ||
				env.Error.Code == 99991679 ||
				env.Error.Code == 99991668 ||
				len(env.Error.PermissionViolations) > 0 ||
				strings.Contains(lower, "scope") ||
				strings.Contains(lower, "permission") ||
				strings.Contains(lower, "权限")
			if isScopeErr {
				scopes := env.Error.PermissionViolations
				if len(scopes) == 0 {
					scopes = []string{"wiki:wiki:readonly", "docx:document:readonly", "drive:drive:readonly", "search:docs:read"}
				}
				return fmt.Errorf("飞书只读权限不足（缺少 %s），请重新执行授权登录以补齐权限：%s",
					strings.Join(scopes, " / "), msg)
			}
			if env.Error.Code == 99991663 || strings.Contains(lower, "not logged in") || strings.Contains(lower, "token") && strings.Contains(lower, "invalid") {
				return fmt.Errorf("飞书登录态已失效，请重新授权登录：%s", msg)
			}
			return fmt.Errorf("飞书接口返回错误：%s", msg)
		}
	}

	text := strings.TrimSpace(string(stderr))
	if text == "" {
		text = strings.TrimSpace(string(stdout))
	}
	lower := strings.ToLower(text)
	if strings.Contains(lower, "scope") || strings.Contains(lower, "permission") || strings.Contains(lower, "99991672") || strings.Contains(lower, "99991679") {
		return fmt.Errorf("飞书只读权限不足（需具备 wiki:wiki:readonly、docx:document:readonly、drive:drive:readonly、search:docs:read），请重新授权登录：%s", truncateText(text, 240))
	}
	if text != "" {
		return fmt.Errorf("执行 lark-cli 失败：%s", truncateText(text, 240))
	}
	return fmt.Errorf("执行 lark-cli 失败：%v", err)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if s := strings.TrimSpace(v); s != "" {
			return s
		}
	}
	return ""
}

func firstMapString(m map[string]any, keys ...string) string {
	for _, k := range keys {
		if raw, ok := m[k]; ok {
			if s, ok := raw.(string); ok && strings.TrimSpace(s) != "" {
				return strings.TrimSpace(s)
			}
		}
	}
	return ""
}

func firstMapInt(m map[string]any, keys ...string) int {
	for _, k := range keys {
		if raw, ok := m[k]; ok {
			switch v := raw.(type) {
			case float64:
				return int(v)
			case int:
				return v
			}
		}
	}
	return 0
}

func truncateText(s string, maxLen int) string {
	r := []rune(strings.TrimSpace(s))
	if len(r) <= maxLen {
		return string(r)
	}
	return string(r[:maxLen]) + "..."
}
