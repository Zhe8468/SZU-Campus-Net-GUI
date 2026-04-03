package main

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"os"
	"strings"
)

// loadConfig 从磁盘读取配置；文件不存在时返回 nil, nil，交给上层视作“尚未配置”。
func loadConfig() (*AppConfig, error) {
	path, err := configFilePath()
	if err != nil {
		return nil, err
	}

	data, err := os.ReadFile(path)
	if err != nil {
		// 配置文件不存在时返回 nil, nil，交给上层判断为“尚未配置”。
		if os.IsNotExist(err) {
			return nil, nil
		}
		return nil, fmt.Errorf("读取配置文件失败: %w", err)
	}

	var config AppConfig
	if err := json.Unmarshal(data, &config); err != nil {
		return nil, fmt.Errorf("配置文件格式无效: %w", err)
	}
	return &config, nil
}

// saveConfig 把配置格式化为 JSON 并写回磁盘，必要时先创建配置目录。
func saveConfig(config *AppConfig) error {
	path, err := configFilePath()
	if err != nil {
		return err
	}
	dir, err := configDir()
	if err != nil {
		return err
	}
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return fmt.Errorf("创建配置目录失败: %w", err)
	}

	// 使用带缩进的 JSON，方便手工查看和排查。
	data, err := json.MarshalIndent(config, "", "  ")
	if err != nil {
		return fmt.Errorf("JSON序列化配置文件失败: %w", err)
	}
	// 0600 只允许当前用户读写，尽量缩小敏感配置的暴露面。
	if err := os.WriteFile(path, data, 0o600); err != nil {
		return fmt.Errorf("写入配置文件失败: %w", err)
	}
	return nil
}

// encryptPassword 只做最基础的非明文混淆，便于放进配置文件。
func encryptPassword(plain string) (string, error) {
	return "b64:" + base64.StdEncoding.EncodeToString([]byte(plain)), nil
}

// decryptPassword 读取当前的 base64 混淆格式。
func decryptPassword(encoded string) (string, error) {
	if !strings.HasPrefix(encoded, "b64:") {
		return "", fmt.Errorf("密文格式无效")
	}

	raw, err := base64.StdEncoding.DecodeString(strings.TrimPrefix(encoded, "b64:"))
	if err != nil {
		return "", fmt.Errorf("密文格式无效: %w", err)
	}
	return string(raw), nil
}
