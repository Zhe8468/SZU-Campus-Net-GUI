package main

import (
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	loginURL = "http://172.30.255.42:801/eportal/portal/login"
	callback = "dr1003"
)

// portalResponse 对应校园网门户返回的 JSONP 内层结构。
type portalResponse struct {
	Result int    `json:"result"`
	Msg    string `json:"msg"`
}

// detectLocalIP 尝试获取当前实际出接口的 IPv4；失败后再退回主机名解析。
func detectLocalIP() string {
	// 通过 UDP“假连接”让系统选出一个实际出接口，从而拿到当前出口 IPv4。
	conn, err := net.Dial("udp", "8.8.8.8:80")
	if err == nil {
		defer conn.Close()
		if udpAddr, ok := conn.LocalAddr().(*net.UDPAddr); ok {
			return udpAddr.IP.String()
		}
	}

	// 如果上面失败，再退回主机名解析；精度可能差一点，但总比拿不到好。
	host, err := os.Hostname()
	if err != nil {
		return ""
	}
	addrs, err := net.LookupIP(host)
	if err != nil {
		return ""
	}
	for _, addr := range addrs {
		if ipv4 := addr.To4(); ipv4 != nil && !ipv4.IsLoopback() {
			return ipv4.String()
		}
	}
	return ""
}

// performPortalLogin 调用校园网门户认证接口，并把返回值转换成统一结果结构。
func performPortalLogin(config *AppConfig, password string) LoginResult {
	// 门户接口通过查询参数接收认证信息，因此先统一构造 payload 再编码。
	query := buildPortalPayload(config, password).Encode()
	requestURL := loginURL + "?" + query

	// 设置超时，避免网络异常时界面长期停在 connecting。
	client := &http.Client{Timeout: 10 * time.Second}
	resp, err := client.Get(requestURL)
	if err != nil {
		return LoginResult{Success: false, Message: fmt.Sprintf("登录请求失败: %v", err)}
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return LoginResult{Success: false, Message: fmt.Sprintf("读取登录响应失败: %v", err)}
	}

	// 已确认门户固定返回 dr1003({...}); 形式的 JSONP。
	success, message := parsePortalResponse(string(body))
	return LoginResult{Success: success, Message: message}
}

// buildPortalPayload 按门户接口约定构造查询参数。
func buildPortalPayload(config *AppConfig, password string) url.Values {
	userIP := config.WLANUserIP
	if userIP == "" {
		// 如果配置里没有缓存 IP，就在这里现查，尽量把请求补完整。
		userIP = detectLocalIP()
	}

	values := url.Values{}
	// 这些字段大多是门户接口约定，真正随用户变化的核心值是账号、密码、IP、MAC。
	values.Set("callback", callback)
	values.Set("login_method", "1")
	values.Set("user_account", ",0,"+config.Account)
	values.Set("user_password", password)
	values.Set("wlan_user_ip", userIP)
	values.Set("wlan_user_ipv6", "")
	values.Set("wlan_user_mac", firstNonEmpty(config.WLANUserMAC, "000000000000"))
	values.Set("wlan_ac_ip", "")
	values.Set("wlan_ac_name", "")
	values.Set("jsVersion", "4.1.3")
	values.Set("terminal_type", "1")
	values.Set("lang", "zh-cn")
	values.Set("v", "2747")
	return values
}

// parsePortalResponse 只解析固定的 dr1003({...}); JSONP 响应。
func parsePortalResponse(body string) (bool, string) {
	trimmed := strings.TrimSpace(body)
	prefix := callback + "("
	suffix := ");"
	if !strings.HasPrefix(trimmed, prefix) || !strings.HasSuffix(trimmed, suffix) {
		return false, "校园网认证失败，门户响应格式异常。"
	}

	rawJSON := strings.TrimSuffix(strings.TrimPrefix(trimmed, prefix), suffix)

	var parsed portalResponse
	if err := json.Unmarshal([]byte(rawJSON), &parsed); err != nil {
		return false, fmt.Sprintf("校园网认证失败，解析门户响应失败: %v", err)
	}

	message := strings.TrimSpace(parsed.Msg)
	if message == "" {
		if parsed.Result == 1 {
			message = "认证成功。"
		} else {
			message = "校园网认证失败，请检查账号和密码。"
		}
	}

	return parsed.Result == 1, message
}

// checkConnectivity 检测外网是否可达
func checkConnectivity() ConnectivityResult {
	client := &http.Client{Timeout: 6 * time.Second}

	resp, err := client.Get("http://www.msftconnecttest.com/connecttest.txt")
	if err != nil {
		return ConnectivityResult{Online: false, Message: "外网不可达，请检查校园网认证状态。"}
	}
	defer resp.Body.Close()

	body, _ := io.ReadAll(io.LimitReader(resp.Body, 64))
	if resp.StatusCode == http.StatusOK && strings.Contains(string(body), "Microsoft Connect Test") {
		return ConnectivityResult{Online: true, Message: "外网连接正常。"}
	}

	return ConnectivityResult{Online: false, Message: "外网不可达，请检查校园网认证状态。"}
}
