# CampusNetGUI

基于 Wails + Go 的校园网自动登录桌面程序。

它的目标很直接：保存校园网账号密码，在应用启动后自动尝试门户认证，并在界面里显示当前认证状态。

## 功能

- 保存校园网账号和密码
- 启动应用后自动尝试连接校园网
- 支持手动注销
- 支持 Windows 开机自启动
- 显示最近一次认证时间、当前状态和门户返回信息

## 快速使用

下载 Releases 中的 `CampusNetGUI.exe` 即可。

## 技术栈

- Go
- Wails v2
- Vite
- Windows 注册表开机自启动

## 运行环境

- Go 1.23+
- Node.js / npm
- Windows

说明：

- 当前自启动实现只支持 Windows
- 校园网认证接口和参数按当前学校门户环境写死，不是通用方案

## 开发运行

先安装前端依赖：

```bash
cd frontend
npm install
```

回到项目根目录后启动 Wails 开发环境：

```bash
wails dev
```

## 构建

前端构建：

```bash
cd frontend
npm run build
```

桌面程序构建：

```bash
wails build
```

## 项目结构

```text
.
├─ app.go                  # 应用状态、配置保存、认证流程
├─ config_store.go         # 配置文件读写与密码混淆存储
├─ network.go              # 校园网门户登录/注销请求
├─ autostart_windows.go    # Windows 开机自启动
├─ main.go                 # Wails 程序入口
├─ frontend/               # 前端界面
└─ build/                  # Wails 构建资源
```

## 配置说明

- 账号密码保存在当前用户配置目录中
- 密码目前只做了简单的 Base64 混淆，不是安全加密
- 删除本地配置后需要重新输入账号密码

## 注意事项

- 当前项目中的校园网登录地址、回调名和参数格式是针对特定校园网门户编写的
- 如果学校门户改版，`network.go` 中的接口和参数可能需要一起调整
- 当前程序把“联网成功”的定义统一为“门户认证成功”
