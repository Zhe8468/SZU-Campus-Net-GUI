package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"github.com/wailsapp/wails/v2/pkg/runtime"
)

const (
	// appName 是应用在用户配置目录下使用的子目录名。
	appName = "CampusNetGUI"
	// configFile 是持久化配置文件的文件名。
	configFile = "config.json"
	// networkActionCooldown 是所有网络请求动作统一使用的冷却时长。
	networkActionCooldown = 10 * time.Second
	// reloginDelayAfterLogout 是“先注销再登录”流程中，注销成功后等待服务端恢复的时长。
	reloginDelayAfterLogout = 10 * time.Second
)

const (
	// StatusMissingConfig 表示当前还没有可用的账号配置。
	StatusMissingConfig = "missing_config"
	// StatusConfigError 表示读取、解密或写入配置时发生错误。
	StatusConfigError = "config_error"
	// StatusSaved 表示配置已保存成功。
	StatusSaved = "saved"
	// StatusConnecting 表示正在向认证门户发起连接请求。
	StatusConnecting = "connecting"
	// StatusOnline 表示最近一次认证成功，当前视为在线。
	StatusOnline = "online"
	// StatusOffline 表示最近一次主动下线成功，当前视为离线。
	StatusOffline = "offline"
	// StatusLoginFailed 表示最近一次登录或登出请求失败。
	StatusLoginFailed = "login_failed"
	// StatusChecking 表示正在执行检查类动作，例如注销当前会话。
	StatusChecking = "checking"
	// StatusIdle 表示应用已加载配置，但当前没有进行网络操作。
	StatusIdle = "idle"
)

// App 是 Wails 应用的主对象，负责维护内存状态并向前端暴露方法。
type App struct {
	// ctx 是 Wails 在 startup 阶段注入的应用上下文，用于日志和事件派发。
	ctx context.Context
	// mu 用于保护 state，避免前端调用和后台 goroutine 同时读写状态导致竞态。
	mu sync.Mutex
	// state 是当前前端展示所需的完整运行时状态快照。
	state AppState
}

// AppConfig 是落盘到本地配置文件中的持久化配置。
type AppConfig struct {
	// Account 是校园网登录账号。
	Account string `json:"account"`
	// PasswordCiphertext 是加密后的密码密文，避免明文写入磁盘。
	PasswordCiphertext string `json:"password_ciphertext"`
	// WLANUserIP 是最近一次认证时使用的本机局域网 IP。
	WLANUserIP string `json:"wlan_user_ip"`
	// WLANUserMAC 是提交给认证门户的网卡 MAC 地址占位值。
	WLANUserMAC string `json:"wlan_user_mac"`
	// AutoStartEnabled 表示用户是否希望系统启动时自动运行本程序。
	AutoStartEnabled bool `json:"auto_start_enabled"`
	// LastStatusMessage 记录最近一次操作后展示给用户的状态文案。
	LastStatusMessage string `json:"last_status_message,omitempty"`
	// LastPortalMessage 记录认证门户返回的原始提示信息。
	LastPortalMessage string `json:"last_portal_message,omitempty"`
	// LastCheckedAt 记录最近一次登录或登出动作发生的时间，使用 RFC3339 格式。
	LastCheckedAt string `json:"last_checked_at,omitempty"`
}

// AppState 是发送给前端界面的运行时状态模型。
type AppState struct {
	// HasConfig 表示本地是否存在可用配置。
	HasConfig bool `json:"hasConfig"`
	// Account 是当前已保存的账号，供前端展示。
	Account string `json:"account"`
	// LastIP 是最近一次操作时探测到的本机 IP。
	LastIP string `json:"lastIP"`
	// AutoStartEnabled 表示配置层面是否启用了开机自启动。
	AutoStartEnabled bool `json:"autoStartEnabled"`
	// AutoStartInstalled 表示系统层面的自启动项当前是否实际存在。
	AutoStartInstalled bool `json:"autoStartInstalled"`
	// Status 是供前端判断界面状态的状态码。
	Status string `json:"status"`
	// StatusMessage 是当前主要状态文案。
	StatusMessage string `json:"statusMessage"`
	// PortalMessage 是认证门户返回的补充信息。
	PortalMessage string `json:"portalMessage"`
	// ConfigPath 是配置文件绝对路径，方便前端展示。
	ConfigPath string `json:"configPath"`
	// LastCheckedAt 是最近一次网络操作的时间戳。
	LastCheckedAt string `json:"lastCheckedAt"`
	// NetworkCooldownUntil 是网络请求按钮的冷却截止时间，使用 RFC3339 格式。
	NetworkCooldownUntil string `json:"networkCooldownUntil"`
	// IsBusy 表示当前是否有互斥的后台操作正在执行。
	IsBusy bool `json:"isBusy"`
}

// PortalResult 表示一次与认证门户交互后的结果。
type PortalResult struct {
	// Success 表示本次请求是否按预期成功。
	Success bool `json:"success"`
	// Message 是门户返回或本地整理后的说明信息。
	Message string `json:"message"`
}

// portalAttempt 封装一次完整认证尝试的上下文，便于后续统一处理状态和持久化。
type portalAttempt struct {
	// Config 是本次请求实际使用的配置对象，里面会包含本次探测到的 IP/MAC。
	Config *AppConfig
	// PortalResult 是认证门户返回的执行结果。
	PortalResult PortalResult
	// CheckedAt 是本次尝试发生的时间戳。
	CheckedAt string
}

// NewApp 初始化应用默认状态，并尽量提前解析配置文件路径。
func NewApp() *App {
	state := AppState{
		Status:        StatusMissingConfig,
		StatusMessage: "请输入校园网账号密码。",
	}
	if path, err := configFilePath(); err == nil {
		state.ConfigPath = path
	}
	return &App{state: state}
}

// startup 是 Wails 生命周期钩子，负责加载本地状态并在需要时自动发起连接。
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx

	if err := a.reloadStateFromDisk(); err != nil {
		a.updateState(func(state *AppState) {
			state.Status = StatusConfigError
			state.StatusMessage = err.Error()
		})
	}

	current := a.GetAppState()
	if !current.HasConfig {
		return
	}

	go func() {
		// 自启动模式下，程序启动时顺手校准一次系统自启动项，避免配置与系统状态不一致。
		if current.AutoStartEnabled {
			if err := ensureAutoStartEnabled(); err != nil {
				a.updateState(func(state *AppState) {
					state.AutoStartInstalled = false
					state.StatusMessage = fmt.Sprintf("已加载配置，但设置开机自启动失败: %v", err)
				})
			}
		}
		if _, err := a.ConnectNow(); err != nil {
			runtime.LogError(a.ctx, err.Error())
		}
	}()
}

// GetAppState 返回当前内存中的状态快照。
func (a *App) GetAppState() AppState {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.state
}

// SaveConfig 校验并保存账号密码，同时立即尝试登录，只有认证成功后才会写入新配置。
func (a *App) SaveConfig(account string, password string) (AppState, error) {
	account = strings.TrimSpace(account)
	password = strings.TrimSpace(password)
	if account == "" || password == "" {
		return a.GetAppState(), errors.New("账号和密码不能为空")
	}

	config, err := loadConfig()
	if err != nil {
		return a.GetAppState(), err
	}
	if config == nil {
		config = defaultConfig()
	}

	candidate := cloneConfig(config)
	candidate.Account = account
	// 是否需要先注销，必须在进入忙碌态前判断；否则 beginNetworkAction 会把状态改成 connecting，
	// 从而让 shouldAttemptLogoutBeforeLogin 总是误判为需要先注销。
	logoutFirst := a.shouldAttemptLogoutBeforeLogin()

	if err := a.beginNetworkAction(StatusConnecting, "正在验证账号并连接校园网..."); err != nil {
		return a.GetAppState(), err
	}

	applyCooldown := true
	err = func() error {
		attempt := runPortalAttempt(candidate, password, logoutFirst, func(logoutMessage string) {
			a.setStatus(
				StatusChecking,
				fmt.Sprintf("正在注销旧会话，%d 秒后重试登录...", int(reloginDelayAfterLogout/time.Second)),
				logoutMessage,
			)
		})
		status, statusMessage := resolvePortalAttempt(attempt)
		if status != StatusOnline {
			a.publishConnectionState(
				config,
				hasSavedCredentials(config),
				candidate.WLANUserIP,
				status,
				statusMessage,
				attempt.PortalResult.Message,
				attempt.CheckedAt,
			)
			applyCooldown = shouldApplySaveConfigCooldown(attempt)
			return errors.New(statusMessage)
		}

		ciphertext, err := encryptPassword(password)
		if err != nil {
			return err
		}

		candidate.PasswordCiphertext = ciphertext
		recordPortalMetadata(candidate, statusMessage, attempt.PortalResult.Message, attempt.CheckedAt)

		if err := saveConfig(candidate); err != nil {
			a.setStatus(StatusConfigError, err.Error(), attempt.PortalResult.Message)
			return err
		}
		if err := persistAutoStartSetting(candidate); err != nil {
			a.setStatus(StatusConfigError, err.Error(), attempt.PortalResult.Message)
			return err
		}

		a.publishConnectionState(
			candidate,
			true,
			candidate.WLANUserIP,
			status,
			statusMessage,
			attempt.PortalResult.Message,
			attempt.CheckedAt,
		)
		return nil
	}()

	a.finishNetworkAction(applyCooldown)
	return a.GetAppState(), err
}

// defaultConfig 返回一份带默认值的配置骨架。
func defaultConfig() *AppConfig {
	return &AppConfig{
		WLANUserMAC:      "000000000000",
		AutoStartEnabled: true,
	}
}

// cloneConfig 复制配置对象，避免在尝试登录时直接修改原配置。
func cloneConfig(config *AppConfig) *AppConfig {
	if config == nil {
		return defaultConfig()
	}

	cloned := *config
	return &cloned
}

// hasSavedCredentials 判断配置里是否已经有可用的账号和密码密文。
func hasSavedCredentials(config *AppConfig) bool {
	return config != nil &&
		strings.TrimSpace(config.Account) != "" &&
		strings.TrimSpace(config.PasswordCiphertext) != ""
}

// preparePortalConfig 就地补齐门户请求所需字段，由调用方决定是否先复制配置。
func preparePortalConfig(config *AppConfig) *AppConfig {
	if config == nil {
		config = defaultConfig()
	}
	if latestIP := detectLocalIP(); latestIP != "" {
		config.WLANUserIP = latestIP
	}
	if config.WLANUserMAC == "" {
		config.WLANUserMAC = "000000000000"
	}
	return config
}

// shouldAttemptLogoutBeforeLogin 根据当前状态决定登录前是否先发起一次注销。
func (a *App) shouldAttemptLogoutBeforeLogin() bool {
	current := a.GetAppState()
	switch current.Status {
	case StatusOnline, StatusConnecting:
		return true
	default:
		return false
	}
}

// runPortalAttempt 按需先注销再登录，并把本次尝试的配置和时间一起打包返回。
func runPortalAttempt(config *AppConfig, password string, logoutFirst bool, afterLogout func(string)) portalAttempt {
	prepared := preparePortalConfig(config)

	if logoutFirst {
		logoutResult := performPortalLogout(prepared)
		if !logoutResult.Success {
			return portalAttempt{
				Config:       prepared,
				PortalResult: logoutResult,
				CheckedAt:    time.Now().Format(time.RFC3339),
			}
		}
		if afterLogout != nil {
			afterLogout(logoutResult.Message)
		}
		// 门户在注销后立刻重登容易命中 nginx 503，这里固定等待一小段时间再发登录。
		time.Sleep(reloginDelayAfterLogout)
	}

	loginResult := performPortalLogin(prepared, password)
	return portalAttempt{
		Config:       prepared,
		PortalResult: loginResult,
		CheckedAt:    time.Now().Format(time.RFC3339),
	}
}

// resolvePortalAttempt 把门户返回结果映射成前端使用的状态码和状态文案。
func resolvePortalAttempt(attempt portalAttempt) (string, string) {
	if !attempt.PortalResult.Success {
		return StatusLoginFailed, firstNonEmpty(attempt.PortalResult.Message, "校园网登录失败。")
	}
	return StatusOnline, firstNonEmpty(attempt.PortalResult.Message, "校园网认证成功。")
}

// recordPortalMetadata 把一次门户操作的结果写回配置对象。
func recordPortalMetadata(config *AppConfig, statusMessage string, portalMessage string, checkedAt string) {
	config.LastStatusMessage = statusMessage
	config.LastPortalMessage = portalMessage
	config.LastCheckedAt = checkedAt
}

// persistAutoStartSetting 根据配置内容同步系统中的开机自启动项。
func persistAutoStartSetting(config *AppConfig) error {
	if config.AutoStartEnabled {
		return ensureAutoStartEnabled()
	}
	return disableAutoStart()
}

// shouldApplySaveConfigCooldown 决定保存账号密码后的失败结果是否还需要追加统一冷却。
func shouldApplySaveConfigCooldown(attempt portalAttempt) bool {
	if attempt.PortalResult.Success {
		return true
	}
	return !isWrongPasswordPortalMessage(attempt.PortalResult.Message)
}

// isWrongPasswordPortalMessage 判断门户提示是否明确表示统一身份认证密码错误。
func isWrongPasswordPortalMessage(message string) bool {
	return strings.Contains(strings.TrimSpace(message), portalMessageWrongPassword)
}

// publishConnectionState 将一次操作结果同步到内存状态，并广播给前端。
func (a *App) publishConnectionState(
	config *AppConfig,
	hasConfig bool,
	observedIP string,
	status string,
	statusMessage string,
	portalMessage string,
	checkedAt string,
) {
	installed, _ := isAutoStartInstalled()
	a.updateState(func(state *AppState) {
		state.HasConfig = hasConfig
		if hasConfig && config != nil {
			state.Account = config.Account
			state.AutoStartEnabled = config.AutoStartEnabled
		} else {
			state.Account = ""
			state.AutoStartEnabled = false
		}
		state.LastIP = firstNonEmpty(observedIP, state.LastIP)
		state.AutoStartInstalled = installed && hasConfig
		state.Status = status
		state.StatusMessage = statusMessage
		state.PortalMessage = portalMessage
		state.LastCheckedAt = checkedAt
	})
}

// loadSavedLoginCredentials 读取已保存配置并解密密码，供直接联网使用。
func (a *App) loadSavedLoginCredentials() (*AppConfig, string, error) {
	config, err := loadConfig()
	if err != nil {
		a.setStatus(StatusConfigError, err.Error(), "")
		return nil, "", err
	}
	if !hasSavedCredentials(config) {
		err = errors.New("未找到可用配置，请先输入账号密码")
		a.setStatus(StatusMissingConfig, err.Error(), "")
		return nil, "", err
	}

	password, err := decryptPassword(config.PasswordCiphertext)
	if err != nil {
		err = fmt.Errorf("配置中的密码无法解密，请重新输入账号密码: %w", err)
		a.setStatus(StatusConfigError, err.Error(), "")
		return nil, "", err
	}
	return config, password, nil
}

// ConnectNow 供前端手动触发立即登录，执行期间会设置忙碌状态并应用请求冷却。
func (a *App) ConnectNow() (AppState, error) {
	config, password, err := a.loadSavedLoginCredentials()
	if err != nil {
		return a.GetAppState(), err
	}

	return a.runNetworkAction(StatusConnecting, "正在连接校园网...", func() error {
		attempt := runPortalAttempt(config, password, false, nil)
		status, statusMessage := resolvePortalAttempt(attempt)
		recordPortalMetadata(config, statusMessage, attempt.PortalResult.Message, attempt.CheckedAt)

		if err := saveConfig(config); err != nil {
			a.setStatus(StatusConfigError, err.Error(), attempt.PortalResult.Message)
			return err
		}
		if config.AutoStartEnabled {
			if err := ensureAutoStartEnabled(); err != nil {
				runtime.LogWarningf(a.ctx, "无法启用开机自启动: %v", err)
			}
		}

		a.publishConnectionState(
			config,
			true,
			config.WLANUserIP,
			status,
			statusMessage,
			attempt.PortalResult.Message,
			attempt.CheckedAt,
		)
		return nil
	})
}

// LogoutNow 立即向认证门户发起注销请求，并把最新结果更新到本地配置和界面。
func (a *App) LogoutNow() (AppState, error) {
	previousStatus := a.GetAppState().Status

	config, err := loadConfig()
	if err != nil {
		a.setStatus(StatusConfigError, err.Error(), "")
		return a.GetAppState(), err
	}
	if config == nil || strings.TrimSpace(config.Account) == "" {
		err = errors.New("未找到可用配置，无法注销")
		a.setStatus(StatusMissingConfig, err.Error(), "")
		return a.GetAppState(), err
	}

	if previousStatus == StatusOffline {
		checkedAt := time.Now().Format(time.RFC3339)
		statusMessage := "已注销当前登录。"
		recordPortalMetadata(config, statusMessage, statusMessage, checkedAt)
		if err := saveConfig(config); err != nil {
			a.setStatus(StatusConfigError, err.Error(), statusMessage)
			return a.GetAppState(), err
		}
		a.publishConnectionState(config, true, config.WLANUserIP, StatusOffline, statusMessage, statusMessage, checkedAt)
		return a.GetAppState(), nil
	}

	return a.runNetworkAction(StatusChecking, "正在注销当前登录...", func() error {
		prepared := preparePortalConfig(cloneConfig(config))
		logoutResult := performPortalLogout(prepared)

		status := StatusOffline
		statusMessage := "已注销当前登录。"
		if !logoutResult.Success {
			status = StatusLoginFailed
			statusMessage = firstNonEmpty(logoutResult.Message, "注销当前登录失败。")
		} else {
			statusMessage = firstNonEmpty(logoutResult.Message, statusMessage)
		}

		config.WLANUserIP = prepared.WLANUserIP
		config.WLANUserMAC = prepared.WLANUserMAC
		recordPortalMetadata(config, statusMessage, logoutResult.Message, time.Now().Format(time.RFC3339))

		if err := saveConfig(config); err != nil {
			a.setStatus(StatusConfigError, err.Error(), logoutResult.Message)
			return err
		}

		a.publishConnectionState(
			config,
			true,
			config.WLANUserIP,
			status,
			statusMessage,
			logoutResult.Message,
			config.LastCheckedAt,
		)
		if !logoutResult.Success {
			return errors.New(statusMessage)
		}
		return nil
	})
}

// UpdateAutoStart 修改开机自启动设置，并同步更新系统中的实际自启动项。
func (a *App) UpdateAutoStart(enabled bool) (AppState, error) {
	config, err := loadConfig()
	if err != nil {
		return a.GetAppState(), err
	}
	if config == nil {
		return a.GetAppState(), errors.New("尚未保存配置，无法修改开机自启动")
	}

	if enabled {
		err = ensureAutoStartEnabled()
	} else {
		err = disableAutoStart()
	}
	if err != nil {
		return a.GetAppState(), err
	}

	config.AutoStartEnabled = enabled
	if err := saveConfig(config); err != nil {
		return a.GetAppState(), err
	}

	installed, _ := isAutoStartInstalled()
	a.updateState(func(state *AppState) {
		state.AutoStartEnabled = enabled
		state.AutoStartInstalled = installed
		if enabled {
			state.StatusMessage = "已启用开机自动运行。"
		} else {
			state.StatusMessage = "已关闭开机自动运行。"
		}
	})
	return a.GetAppState(), nil
}

// ClearConfig 删除本地配置，并顺带关闭系统自启动项。
func (a *App) ClearConfig() (AppState, error) {
	path, err := configFilePath()
	if err != nil {
		return a.GetAppState(), err
	}
	if err := disableAutoStart(); err != nil {
		runtime.LogWarningf(a.ctx, "无法在清除配置时关闭开机自启动: %v", err)
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return a.GetAppState(), err
	}

	a.updateState(func(state *AppState) {
		state.HasConfig = false
		state.Account = ""
		state.LastIP = ""
		state.AutoStartEnabled = false
		state.AutoStartInstalled = false
		state.Status = StatusMissingConfig
		state.StatusMessage = "配置已清除，请重新输入校园网账号密码。"
		state.PortalMessage = ""
		state.LastCheckedAt = ""
		state.NetworkCooldownUntil = ""
	})

	return a.GetAppState(), nil
}

// reloadStateFromDisk 从磁盘恢复配置，并据此重建应用启动后的初始界面状态。
func (a *App) reloadStateFromDisk() error {
	config, err := loadConfig()
	if err != nil {
		return err
	}

	installed, _ := isAutoStartInstalled()
	if config == nil {
		a.updateState(func(state *AppState) {
			state.HasConfig = false
			state.Account = ""
			state.LastIP = ""
			state.AutoStartEnabled = false
			state.AutoStartInstalled = false
			state.Status = StatusMissingConfig
			state.StatusMessage = "请输入校园网账号密码。"
			state.PortalMessage = ""
			state.LastCheckedAt = ""
			state.NetworkCooldownUntil = ""
		})
		return nil
	}

	a.updateState(func(state *AppState) {
		state.HasConfig = true
		state.Account = config.Account
		state.LastIP = config.WLANUserIP
		state.AutoStartEnabled = config.AutoStartEnabled
		state.AutoStartInstalled = installed
		state.Status = StatusIdle
		state.StatusMessage = firstNonEmpty(config.LastStatusMessage, "已加载配置，等待联网。")
		state.PortalMessage = config.LastPortalMessage
		state.LastCheckedAt = config.LastCheckedAt
		state.NetworkCooldownUntil = ""
	})
	return nil
}

// runNetworkAction 统一封装网络请求的互斥、冷却和返回状态。
func (a *App) runNetworkAction(status string, message string, action func() error) (AppState, error) {
	if err := a.beginNetworkAction(status, message); err != nil {
		return a.GetAppState(), err
	}

	err := action()
	a.finishNetworkAction(true)
	return a.GetAppState(), err
}

// beginNetworkAction 在进入网络请求前设置忙碌标记，并检查冷却窗口。
func (a *App) beginNetworkAction(status string, message string) error {
	a.mu.Lock()
	defer a.mu.Unlock()

	if a.state.IsBusy {
		return errors.New("当前正在处理请求")
	}
	now := time.Now()
	if remaining := a.remainingNetworkCooldownLocked(now); remaining > 0 {
		return errors.New(formatNetworkCooldownError(remaining))
	}

	a.state.IsBusy = true
	a.state.NetworkCooldownUntil = ""
	a.state.Status = status
	a.state.StatusMessage = message
	a.emitStateLocked()
	return nil
}

// finishNetworkAction 清除忙碌标记，并按策略决定是否从当前时间开始计算新的冷却窗口。
func (a *App) finishNetworkAction(applyCooldown bool) {
	a.mu.Lock()
	a.state.IsBusy = false
	if applyCooldown {
		a.state.NetworkCooldownUntil = time.Now().Add(networkActionCooldown).Format(time.RFC3339)
	} else {
		a.state.NetworkCooldownUntil = ""
	}
	a.emitStateLocked()
	a.mu.Unlock()
}

// remainingNetworkCooldownLocked 计算当前状态还剩多少冷却时间。调用方必须已持有状态锁。
func (a *App) remainingNetworkCooldownLocked(now time.Time) time.Duration {
	if strings.TrimSpace(a.state.NetworkCooldownUntil) == "" {
		return 0
	}
	until, err := time.Parse(time.RFC3339, a.state.NetworkCooldownUntil)
	if err != nil || !until.After(now) {
		return 0
	}
	return until.Sub(now)
}

// formatNetworkCooldownError 把剩余冷却时间转换成适合展示的错误文案。
func formatNetworkCooldownError(remaining time.Duration) string {
	// 类似于 (a + b - 1) / b 表示把 a/b 改成向上取整。
	seconds := int((remaining + time.Second - 1) / time.Second)
	if seconds < 1 {
		seconds = 1
	}
	return fmt.Sprintf("操作过于频繁，请在 %d 秒后重试。", seconds)
}

// setStatus 是对 updateState 的轻量封装，用于只更新几个核心状态字段。
func (a *App) setStatus(status string, message string, portalMessage string) {
	a.updateState(func(state *AppState) {
		state.Status = status
		state.StatusMessage = message
		state.PortalMessage = portalMessage
	})
}

// updateState 在持锁状态下修改应用状态，并确保变更后通知前端。
func (a *App) updateState(mutator func(*AppState)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	mutator(&a.state)
	if a.state.ConfigPath == "" {
		if path, err := configFilePath(); err == nil {
			a.state.ConfigPath = path
		}
	}
	a.emitStateLocked()
}

// emitStateLocked 在已经持有状态锁的前提下，把最新状态通过 Wails 事件发送给前端。
func (a *App) emitStateLocked() {
	if a.ctx == nil {
		return
	}
	runtime.EventsEmit(a.ctx, "state-changed", a.state)
}

// configDir 返回本应用在当前用户配置目录下的专属配置文件夹。
func configDir() (string, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("无法获取用户配置目录: %w", err)
	}
	return filepath.Join(root, appName), nil
}

// configFilePath 返回配置文件的绝对路径。
func configFilePath() (string, error) {
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, configFile), nil
}

// firstNonEmpty 返回第一个非空白字符串，常用于选择“优先值 + 兜底值”。
func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
