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
	appName    = "CampusNetGUI"
	configFile = "config.json"
)

const (
	StatusMissingConfig = "missing_config"
	StatusConfigError   = "config_error"
	StatusSaved         = "saved"
	StatusConnecting    = "connecting"
	StatusOnline        = "online"
	StatusOffline       = "offline"
	StatusLoginFailed   = "login_failed"
	StatusChecking      = "checking"
	StatusIdle          = "idle"
)

type App struct {
	ctx   context.Context
	mu    sync.Mutex
	state AppState
}

type AppConfig struct {
	Account            string `json:"account"`
	PasswordCiphertext string `json:"password_ciphertext"`
	WLANUserIP         string `json:"wlan_user_ip"`
	WLANUserMAC        string `json:"wlan_user_mac"`
	AutoStartEnabled   bool   `json:"auto_start_enabled"`
	LastStatusMessage  string `json:"last_status_message,omitempty"`
	LastPortalMessage  string `json:"last_portal_message,omitempty"`
	LastCheckedAt      string `json:"last_checked_at,omitempty"`
}

type AppState struct {
	HasConfig          bool   `json:"hasConfig"`
	Account            string `json:"account"`
	LastIP             string `json:"lastIP"`
	AutoStartEnabled   bool   `json:"autoStartEnabled"`
	AutoStartInstalled bool   `json:"autoStartInstalled"`
	Status             string `json:"status"`
	StatusMessage      string `json:"statusMessage"`
	PortalMessage      string `json:"portalMessage"`
	ConfigPath         string `json:"configPath"`
	LastCheckedAt      string `json:"lastCheckedAt"`
	IsBusy             bool   `json:"isBusy"`
}

type LoginResult struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}

type portalAttempt struct {
	Config       *AppConfig
	PortalResult LoginResult
	CheckedAt    string
}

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

func (a *App) GetAppState() AppState {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.state
}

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
		config = &AppConfig{
			WLANUserMAC:      "000000000000",
			AutoStartEnabled: true,
		}
	}

	candidate := cloneConfig(config)
	candidate.Account = account
	candidate.WLANUserIP = detectLocalIP()
	if candidate.WLANUserMAC == "" {
		candidate.WLANUserMAC = "000000000000"
	}

	attempt := runPortalAttempt(candidate, password, a.shouldAttemptLogoutBeforeLogin())
	status, statusMessage := resolvePortalAttempt(attempt)
	if status != StatusOnline {
		hasConfig := config.Account != "" && config.PasswordCiphertext != ""
		a.publishConnectionState(config, hasConfig, candidate.WLANUserIP, status, statusMessage, attempt.PortalResult.Message, attempt.CheckedAt)
		return a.GetAppState(), errors.New(statusMessage)
	}

	ciphertext, err := encryptPassword(password)
	if err != nil {
		return a.GetAppState(), err
	}

	candidate.PasswordCiphertext = ciphertext
	candidate.LastStatusMessage = statusMessage
	candidate.LastPortalMessage = attempt.PortalResult.Message
	candidate.LastCheckedAt = attempt.CheckedAt

	if err := saveConfig(candidate); err != nil {
		return a.GetAppState(), err
	}
	if candidate.AutoStartEnabled {
		if err := ensureAutoStartEnabled(); err != nil {
			return a.GetAppState(), err
		}
	} else {
		if err := disableAutoStart(); err != nil {
			return a.GetAppState(), err
		}
	}

	a.publishConnectionState(candidate, true, candidate.WLANUserIP, status, statusMessage, attempt.PortalResult.Message, attempt.CheckedAt)
	return a.GetAppState(), nil
}

func cloneConfig(config *AppConfig) *AppConfig {
	if config == nil {
		return &AppConfig{
			WLANUserMAC:      "000000000000",
			AutoStartEnabled: true,
		}
	}

	cloned := *config
	return &cloned
}

func (a *App) shouldAttemptLogoutBeforeLogin() bool {
	current := a.GetAppState()
	switch current.Status {
	case StatusOnline, StatusConnecting:
		return true
	default:
		return false
	}
}

func runPortalAttempt(config *AppConfig, password string, logoutFirst bool) portalAttempt {
	prepared := cloneConfig(config)
	if latestIP := detectLocalIP(); latestIP != "" {
		prepared.WLANUserIP = latestIP
	}
	if prepared.WLANUserMAC == "" {
		prepared.WLANUserMAC = "000000000000"
	}

	if logoutFirst {
		logoutResult := performPortalLogout(prepared)
		if !logoutResult.Success {
			return portalAttempt{
				Config:       prepared,
				PortalResult: logoutResult,
				CheckedAt:    time.Now().Format(time.RFC3339),
			}
		}
	}

	loginResult := performPortalLogin(prepared, password)
	return portalAttempt{
		Config:       prepared,
		PortalResult: loginResult,
		CheckedAt:    time.Now().Format(time.RFC3339),
	}
}

func resolvePortalAttempt(attempt portalAttempt) (string, string) {
	if !attempt.PortalResult.Success {
		return StatusLoginFailed, firstNonEmpty(attempt.PortalResult.Message, "校园网登录失败。")
	}
	return StatusOnline, firstNonEmpty(attempt.PortalResult.Message, "校园网认证成功。")
}

func (a *App) publishConnectionState(config *AppConfig, hasConfig bool, observedIP string, status string, statusMessage string, portalMessage string, checkedAt string) {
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

func (a *App) connectWithSavedConfig(logoutFirst bool) (AppState, error) {
	config, err := loadConfig()
	if err != nil {
		a.setStatus(StatusConfigError, err.Error(), "")
		return a.GetAppState(), err
	}
	if config == nil || config.Account == "" || config.PasswordCiphertext == "" {
		err = errors.New("未找到可用配置，请先输入账号密码")
		a.setStatus(StatusMissingConfig, err.Error(), "")
		return a.GetAppState(), err
	}

	password, err := decryptPassword(config.PasswordCiphertext)
	if err != nil {
		err = fmt.Errorf("配置中的密码无法解密，请重新输入账号密码: %w", err)
		a.setStatus(StatusConfigError, err.Error(), "")
		return a.GetAppState(), err
	}

	attempt := runPortalAttempt(config, password, logoutFirst && a.shouldAttemptLogoutBeforeLogin())
	status, statusMessage := resolvePortalAttempt(attempt)
	config.WLANUserIP = attempt.Config.WLANUserIP
	config.WLANUserMAC = attempt.Config.WLANUserMAC
	config.LastStatusMessage = statusMessage
	config.LastPortalMessage = attempt.PortalResult.Message
	config.LastCheckedAt = attempt.CheckedAt

	if err := saveConfig(config); err != nil {
		a.setStatus(StatusConfigError, err.Error(), attempt.PortalResult.Message)
		return a.GetAppState(), err
	}

	if config.AutoStartEnabled {
		if err := ensureAutoStartEnabled(); err != nil {
			runtime.LogWarningf(a.ctx, "无法启用开机自启动: %v", err)
		}
	}

	a.publishConnectionState(config, true, config.WLANUserIP, status, statusMessage, attempt.PortalResult.Message, attempt.CheckedAt)
	return a.GetAppState(), nil
}

func (a *App) ConnectNow() (AppState, error) {
	if !a.beginBusy(StatusConnecting, "正在连接校园网...") {
		return a.GetAppState(), errors.New("当前正在处理请求")
	}
	defer a.finishBusy()

	return a.connectWithSavedConfig(false)
}

func (a *App) RecheckConnectivity() (AppState, error) {
	return a.GetAppState(), errors.New("当前版本已移除联网状态检测功能")
}

func (a *App) LogoutNow() (AppState, error) {
	previousStatus := a.GetAppState().Status
	if !a.beginBusy(StatusChecking, "正在注销当前登录...") {
		return a.GetAppState(), errors.New("当前正在处理请求")
	}
	defer a.finishBusy()

	config, err := loadConfig()
	if err != nil {
		a.setStatus(StatusConfigError, err.Error(), "")
		return a.GetAppState(), err
	}
	if config == nil || config.Account == "" {
		err = errors.New("未找到可用配置，无法注销")
		a.setStatus(StatusMissingConfig, err.Error(), "")
		return a.GetAppState(), err
	}

	if previousStatus == StatusOffline {
		checkedAt := time.Now().Format(time.RFC3339)
		statusMessage := "已注销当前登录。"
		config.LastStatusMessage = statusMessage
		config.LastPortalMessage = statusMessage
		config.LastCheckedAt = checkedAt
		if err := saveConfig(config); err != nil {
			a.setStatus(StatusConfigError, err.Error(), statusMessage)
			return a.GetAppState(), err
		}
		a.publishConnectionState(config, true, config.WLANUserIP, StatusOffline, statusMessage, statusMessage, checkedAt)
		return a.GetAppState(), nil
	}

	prepared := cloneConfig(config)
	if latestIP := detectLocalIP(); latestIP != "" {
		prepared.WLANUserIP = latestIP
	}
	if prepared.WLANUserMAC == "" {
		prepared.WLANUserMAC = "000000000000"
	}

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
	config.LastStatusMessage = statusMessage
	config.LastPortalMessage = logoutResult.Message
	config.LastCheckedAt = time.Now().Format(time.RFC3339)

	if err := saveConfig(config); err != nil {
		a.setStatus(StatusConfigError, err.Error(), logoutResult.Message)
		return a.GetAppState(), err
	}

	a.publishConnectionState(config, true, config.WLANUserIP, status, statusMessage, logoutResult.Message, config.LastCheckedAt)
	if !logoutResult.Success {
		return a.GetAppState(), errors.New(statusMessage)
	}
	return a.GetAppState(), nil
}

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
	})

	return a.GetAppState(), nil
}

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
	})
	return nil
}

func (a *App) beginBusy(status string, message string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.state.IsBusy {
		return false
	}
	a.state.IsBusy = true
	a.state.Status = status
	a.state.StatusMessage = message
	a.emitStateLocked()
	return true
}

func (a *App) finishBusy() {
	a.mu.Lock()
	a.state.IsBusy = false
	a.emitStateLocked()
	a.mu.Unlock()
}

func (a *App) setStatus(status string, message string, portalMessage string) {
	a.updateState(func(state *AppState) {
		state.Status = status
		state.StatusMessage = message
		state.PortalMessage = portalMessage
	})
}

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

func (a *App) emitStateLocked() {
	if a.ctx == nil {
		return
	}
	runtime.EventsEmit(a.ctx, "state-changed", a.state)
}

func configDir() (string, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("无法获取用户配置目录: %w", err)
	}
	return filepath.Join(root, appName), nil
}

func configFilePath() (string, error) {
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, configFile), nil
}

func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
