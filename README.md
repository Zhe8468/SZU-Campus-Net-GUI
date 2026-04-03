# CampusNetGUI

一个基于 Wails + Go 的校园网自动登录桌面程序。

它的目标很简单：保存校园网账号密码，在应用启动后自动尝试认证，并在界面里显示当前联网状态。

## 功能

- 保存校园网账号和密码
- 启动应用后自动尝试连接校园网
- 检测外网是否可用
- 支持 Windows 开机自启动
- 显示最近一次检测时间、当前状态和门户返回信息

## 如何快速使用

下载Releases里面的CampusNetGUI.exe程序即可

## 技术栈

- Go
- Wails v2
- Vite
- 原生 Windows 注册表自启动

## 运行环境

- Go 1.23+
- Node.js / npm
- Windows

说明：

- 当前自启动实现只写了 Windows 版本
- 校园网认证接口和参数是按当前学校门户环境写死的，不是通用方案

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
├─ app.go                  # 应用状态、配置保存、联网流程
├─ config_store.go         # 配置文件读写与密码混淆存储
├─ network.go              # 校园网认证请求与外网连通性检测
├─ autostart_windows.go    # Windows 开机自启动
├─ main.go                 # Wails 程序入口
├─ frontend/               # 前端界面
└─ build/                  # Wails 构建资源
```

## 配置说明

- 账号密码会保存在当前用户配置目录下
- 密码目前只做了简单的 Base64 混淆，不是安全加密
- 删除本地配置后需要重新输入账号密码

## 注意事项

- 当前项目里的校园网登录地址、回调名和参数格式是针对特定校园网门户写的
- 如果学校门户改版，`network.go` 里的接口和参数可能需要一起调整
- 外网检测目前使用微软连通性检测地址，如果网络环境拦截该地址，需要替换成更适合的探测点


