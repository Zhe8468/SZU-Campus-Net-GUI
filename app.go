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

// App 是 Wails 暴露给前端的主入口，负责协调配置、联网流程和界面状态。
type App struct {
	ctx   context.Context
	mu    sync.Mutex
	state AppState
}

// AppConfig 是落盘保存的配置，保存的是下次启动仍需要恢复的信息。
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

// AppState 是发给前端的即时状态快照，字段更偏向 UI 展示语义。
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

// LoginResult 表示一次门户认证的结果。
type LoginResult struct {
	Success bool   `json:"success"`
	Message string `json:"message"`
}

// ConnectivityResult 表示一次外网连通性检测结果。
type ConnectivityResult struct {
	Online  bool   `json:"online"`
	Message string `json:"message"`
}

// NewApp 只初始化默认内存状态；磁盘恢复和自动联网放在 startup 中处理。
func NewApp() *App {
	state := AppState{
		// 应用刚启动、尚未读取磁盘配置时，先给前端一个安全的默认状态。
		Status:        StatusMissingConfig,
		StatusMessage: "请先输入校园网账号密码。",
	}
	// 配置路径提前算出来只是为了给前端展示，不影响应用能否继续启动。
	if path, err := configFilePath(); err == nil {
		state.ConfigPath = path
	}
	return &App{state: state}
}

// startup 是 Wails 启动回调，用于恢复磁盘状态并在已有配置时尝试自动联网。
func (a *App) startup(ctx context.Context) {
	a.ctx = ctx

	// 启动时先从磁盘恢复最近一次保存的配置和状态快照。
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

	// 自动联网放到后台执行，避免阻塞窗口首屏渲染。
	go func() {
		// 启动时再次确保开机自启动项存在。
		// 这是幂等校准，不是重复安装；目的是修复注册表项被删除或程序路径变化的情况。
		if current.AutoStartEnabled {
			if err := ensureAutoStartEnabled(); err != nil {
				a.updateState(func(state *AppState) {
					state.AutoStartInstalled = false
					state.StatusMessage = fmt.Sprintf("已加载配置，但设置开机自启失败: %v", err)
				})
			}
		}
		if _, err := a.ConnectNow(); err != nil {
			runtime.LogError(a.ctx, err.Error())
		}
	}()
}

// GetAppState 返回当前状态的副本，供前端拉取初始状态使用。
func (a *App) GetAppState() AppState {
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.state
}

// SaveConfig 保存账号密码并刷新当前状态，但不直接承担完整联网流程。
func (a *App) SaveConfig(account string, password string) (AppState, error) {
	// 先 trim，避免用户误输空格导致“看起来一样、实际认证失败”。
	account = strings.TrimSpace(account)
	password = strings.TrimSpace(password)
	if account == "" || password == "" {
		return a.GetAppState(), errors.New("账号和密码不能为空")
	}

	// 读取旧配置是为了保留其中不需要被本次表单覆盖的字段。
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

	ciphertext, err := encryptPassword(password)
	if err != nil {
		return a.GetAppState(), err
	}

	// 这里更新的是“下次启动仍需要恢复”的核心配置。
	config.Account = account
	config.PasswordCiphertext = ciphertext
	config.WLANUserIP = detectLocalIP()
	if config.WLANUserMAC == "" {
		config.WLANUserMAC = "000000000000"
	}
	config.LastStatusMessage = "配置已保存。"
	config.LastPortalMessage = ""
	config.LastCheckedAt = time.Now().Format(time.RFC3339)

	if err := saveConfig(config); err != nil {
		return a.GetAppState(), err
	}
	// 配置落盘后，立即让系统层自启动状态与配置保持一致。
	if config.AutoStartEnabled {
		if err := ensureAutoStartEnabled(); err != nil {
			return a.GetAppState(), err
		}
	} else {
		if err := disableAutoStart(); err != nil {
			return a.GetAppState(), err
		}
	}
	// 检查注册表中的自启动命令是否与当前程序路径一致。
	installed, _ := isAutoStartInstalled()
	a.updateState(func(state *AppState) {
		// 内存态更偏向前端展示，不是简单照抄磁盘结构。
		state.HasConfig = true
		state.Account = config.Account
		state.LastIP = config.WLANUserIP
		state.AutoStartEnabled = config.AutoStartEnabled
		state.AutoStartInstalled = installed
		state.Status = StatusSaved
		state.StatusMessage = "配置已保存，准备联网。"
		state.PortalMessage = ""
		state.LastCheckedAt = config.LastCheckedAt
	})

	return a.GetAppState(), nil
}

// ConnectNow 立即发起校园网认证，并在认证后检测外网是否真的可达。
func (a *App) ConnectNow() (AppState, error) {
	if !a.beginBusy(StatusConnecting, "正在连接校园网...") {
		return a.GetAppState(), errors.New("当前正在处理请求")
	}
	defer a.finishBusy()

	// 每次连接都从磁盘重新读取，保证这里使用的是最新配置。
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

	// 连接前重新探测本机出口 IP，避免使用过时缓存。
	if latestIP := detectLocalIP(); latestIP != "" {
		config.WLANUserIP = latestIP
	}
	if config.WLANUserMAC == "" {
		config.WLANUserMAC = "000000000000"
	}

	// 门户认证成功不等于外网一定可用，因此这里做两层判断。
	loginResult := performPortalLogin(config, password)
	connectivity := checkConnectivity()

	// 给用户看的最终状态，优先以“外网是否真的可用”为准。
	switch {
	case connectivity.Online:
		config.LastStatusMessage = connectivity.Message
	case loginResult.Success:
		config.LastStatusMessage = "校园网认证成功，但外网检测失败。"
	default:
		config.LastStatusMessage = firstNonEmpty(loginResult.Message, connectivity.Message, "校园网登录失败。")
	}
	config.LastPortalMessage = loginResult.Message
	config.LastCheckedAt = time.Now().Format(time.RFC3339)

	// 即使认证失败，也把这次尝试的时间、IP 和门户返回信息保存下来，便于排查。
	if err := saveConfig(config); err != nil {
		a.setStatus(StatusConfigError, err.Error(), loginResult.Message)
		return a.GetAppState(), err
	}

	if config.AutoStartEnabled {
		if err := ensureAutoStartEnabled(); err != nil {
			runtime.LogWarningf(a.ctx, "无法启用开机自启动: %v", err)
		}
	}

	installed, _ := isAutoStartInstalled()
	a.updateState(func(state *AppState) {
		// 先同步静态信息，再根据联网结论设置最终状态。
		state.HasConfig = true
		state.Account = config.Account
		state.LastIP = config.WLANUserIP
		state.AutoStartEnabled = config.AutoStartEnabled
		state.AutoStartInstalled = installed
		state.PortalMessage = loginResult.Message
		state.LastCheckedAt = config.LastCheckedAt

		// 这里的判断要和上面对磁盘配置的写法保持一致，避免界面和缓存表达不同结论。
		switch {
		case connectivity.Online:
			state.Status = StatusOnline
			state.StatusMessage = connectivity.Message
		case loginResult.Success:
			state.Status = StatusOffline
			state.StatusMessage = "校园网认证成功，但外网检测失败。"
		default:
			state.Status = StatusLoginFailed
			state.StatusMessage = firstNonEmpty(loginResult.Message, connectivity.Message, "校园网登录失败。")
		}
	})

	return a.GetAppState(), nil
}

// RecheckConnectivity 只做外网连通性检测，不重新提交门户登录。
func (a *App) RecheckConnectivity() (AppState, error) {
	if !a.beginBusy(StatusChecking, "正在检测外网连通性...") {
		return a.GetAppState(), errors.New("当前正在处理请求")
	}
	defer a.finishBusy()

	// 这里只做“复检外网”，不重新提交门户认证。
	config, err := loadConfig()
	if err != nil {
		a.setStatus(StatusConfigError, err.Error(), "")
		return a.GetAppState(), err
	}

	result := checkConnectivity()
	installed, _ := isAutoStartInstalled()
	now := time.Now().Format(time.RFC3339)

	if config != nil {
		// 有配置时把最近一次复检结果写回磁盘，方便下次启动后查看。
		config.LastStatusMessage = result.Message
		config.LastCheckedAt = now
		if err := saveConfig(config); err != nil {
			runtime.LogWarningf(a.ctx, "无法保存网络连通性状态: %v", err)
		}
	}

	a.updateState(func(state *AppState) {
		state.AutoStartInstalled = installed
		state.LastCheckedAt = now
		if result.Online {
			state.Status = StatusOnline
		} else {
			state.Status = StatusOffline
		}
		state.StatusMessage = result.Message
	})

	return a.GetAppState(), nil
}

// UpdateAutoStart 切换开机自启动，并把结果同步回配置文件和当前状态。
func (a *App) UpdateAutoStart(enabled bool) (AppState, error) {
	config, err := loadConfig()
	if err != nil {
		return a.GetAppState(), err
	}
	if config == nil {
		return a.GetAppState(), errors.New("尚未保存配置，无法修改开机自启")
	}

	// 先改系统层，再写配置文件；这样配置中保存的是已执行后的结果。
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
		// 用户期望值和系统实际状态都保留，方便排查“配置打开但系统没生效”的问题。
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

// ClearConfig 删除本地配置并关闭开机自启动，使应用回到未配置状态。
func (a *App) ClearConfig() (AppState, error) {
	path, err := configFilePath()
	if err != nil {
		return a.GetAppState(), err
	}
	// 清配置前先尽力关闭自启动，避免系统里留下孤立启动项。
	if err := disableAutoStart(); err != nil {
		runtime.LogWarningf(a.ctx, "无法在清除配置时关闭开机自启动: %v", err)
	}
	if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
		return a.GetAppState(), err
	}

	a.updateState(func(state *AppState) {
		// 清空后前端应回到“首次使用”视角，因此相关字段一并复位。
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

// reloadStateFromDisk 根据磁盘配置恢复 UI 初始状态，不做联网。
func (a *App) reloadStateFromDisk() error {
	config, err := loadConfig()
	if err != nil {
		return err
	}

	installed, _ := isAutoStartInstalled()
	if config == nil {
		// 没有配置文件不是异常，只说明用户还没有做首次配置。
		a.updateState(func(state *AppState) {
			state.HasConfig = false
			state.Account = ""
			state.LastIP = ""
			state.AutoStartEnabled = false
			state.AutoStartInstalled = false
			state.Status = StatusMissingConfig
			state.StatusMessage = "请先输入校园网账号密码。"
			state.PortalMessage = ""
			state.LastCheckedAt = ""
		})
		return nil
	}

	a.updateState(func(state *AppState) {
		// 启动时并没有立即重跑联网检测，所以这里只能恢复到 idle，
		// 并把上次保存下来的提示信息展示出来。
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

// beginBusy 尝试进入忙碌状态；若已有操作在执行则拒绝本次请求。
func (a *App) beginBusy(status string, message string) bool {
	a.mu.Lock()
	defer a.mu.Unlock()
	// 通过 IsBusy 串行化耗时操作，避免用户连续点击造成状态互相覆盖。
	if a.state.IsBusy {
		return false
	}
	a.state.IsBusy = true
	a.state.Status = status
	a.state.StatusMessage = message
	a.emitStateLocked()
	return true
}

// finishBusy 清除忙碌标记并通知前端。
func (a *App) finishBusy() {
	a.mu.Lock()
	a.state.IsBusy = false
	a.emitStateLocked()
	a.mu.Unlock()
}

// setStatus 是对常见状态字段更新的轻量封装。
func (a *App) setStatus(status string, message string, portalMessage string) {
	a.updateState(func(state *AppState) {
		state.Status = status
		state.StatusMessage = message
		state.PortalMessage = portalMessage
	})
}

// updateState 在持锁条件下原子更新状态，并把最新快照广播给前端。
func (a *App) updateState(mutator func(*AppState)) {
	a.mu.Lock()
	defer a.mu.Unlock()
	// mutator 只负责修改字段，其余的加锁、补路径、发事件都统一在这里处理。
	mutator(&a.state)
	if a.state.ConfigPath == "" {
		if path, err := configFilePath(); err == nil {
			a.state.ConfigPath = path
		}
	}
	a.emitStateLocked()
}

// emitStateLocked 把当前状态推送到前端事件总线；调用方必须已持锁。
func (a *App) emitStateLocked() {
	if a.ctx == nil {
		return
	}
	runtime.EventsEmit(a.ctx, "state-changed", a.state)
}

// configDir 返回应用在当前用户配置目录下的专属文件夹。
func configDir() (string, error) {
	root, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("无法获取用户配置目录: %w", err)
	}
	return filepath.Join(root, appName), nil
}

// configFilePath 返回配置文件完整路径。
func configFilePath() (string, error) {
	dir, err := configDir()
	if err != nil {
		return "", err
	}
	return filepath.Join(dir, configFile), nil
}

// firstNonEmpty 返回参数中第一个非空字符串，用于合并多来源提示信息。
func firstNonEmpty(values ...string) string {
	for _, value := range values {
		if strings.TrimSpace(value) != "" {
			return value
		}
	}
	return ""
}
