package main

import (
	"fmt"
	"os"

	"golang.org/x/sys/windows/registry"
)

const (
	runKeyPath   = `Software\Microsoft\Windows\CurrentVersion\Run`
	runValueName = appName
)

// ensureAutoStartEnabled 把程序写入当前用户的 Run 注册表项，实现开机自启动。
func ensureAutoStartEnabled() error {
	// 启动项写入的是当前程序 exe 的绝对路径。
	command, err := autoStartCommand()
	if err != nil {
		return err
	}

	// CreateKey 在项不存在时会创建，存在时直接打开，适合这里的幂等写入。
	key, _, err := registry.CreateKey(registry.CURRENT_USER, runKeyPath, registry.QUERY_VALUE|registry.SET_VALUE)
	if err != nil {
		return fmt.Errorf("打开启动项注册表失败: %w", err)
	}
	defer key.Close()

	if err := key.SetStringValue(runValueName, command); err != nil {
		return fmt.Errorf("写入启动项失败: %w", err)
	}
	return nil
}

// disableAutoStart 删除开机自启动项；如果本来不存在则直接视为成功。
func disableAutoStart() error {
	// 关闭自启动不需要读取值内容，只需要删除对应注册表值。
	key, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.SET_VALUE)
	if err != nil {
		if errorsIsNotExist(err) {
			return nil
		}
		return fmt.Errorf("打开启动项注册表失败: %w", err)
	}
	defer key.Close()

	if err := key.DeleteValue(runValueName); err != nil && !errorsIsNotExist(err) {
		return fmt.Errorf("删除启动项失败: %w", err)
	}
	return nil
}

// isAutoStartInstalled 检查注册表中的自启动命令是否与当前程序路径一致。
func isAutoStartInstalled() (bool, error) {
	// 这里不是只看“有没有同名项”，而是验证它是否真的指向当前程序。
	key, err := registry.OpenKey(registry.CURRENT_USER, runKeyPath, registry.QUERY_VALUE)
	if err != nil {
		if errorsIsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("读取启动项注册表失败: %w", err)
	}
	defer key.Close()

	currentValue, _, err := key.GetStringValue(runValueName)
	if err != nil {
		if errorsIsNotExist(err) {
			return false, nil
		}
		return false, fmt.Errorf("读取启动项失败: %w", err)
	}

	command, err := autoStartCommand()
	if err != nil {
		return false, err
	}
	return currentValue == command, nil
}

// autoStartCommand 构造写入注册表的启动命令，并对路径加引号以兼容空格目录。
func autoStartCommand() (string, error) {
	executable, err := os.Executable()
	if err != nil {
		return "", fmt.Errorf("获取程序路径失败: %w", err)
	}
	return fmt.Sprintf(`"%s"`, executable), nil
}

// errorsIsNotExist 统一判断注册表键或值不存在的情况。
func errorsIsNotExist(err error) bool {
	return err == registry.ErrNotExist
}
