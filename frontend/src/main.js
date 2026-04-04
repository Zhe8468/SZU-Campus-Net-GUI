import "./style.css";
import "./app.css";

import { ClearConfig, ConnectNow, GetAppState, RecheckConnectivity, SaveConfig, UpdateAutoStart } from "../wailsjs/go/main/App";
import { BrowserOpenURL, EventsOn } from "../wailsjs/runtime/runtime";

const appRoot = document.querySelector("#app");

const ui = {
  editing: false,
  pending: false,
  error: "",
  modal: null,
  form: {
    account: "",
    password: "",
  },
  state: {
    hasConfig: false,
    account: "",
    lastIP: "",
    autoStartEnabled: false,
    autoStartInstalled: false,
    status: "missing_config",
    statusMessage: "请先输入校园网账号密码。",
    portalMessage: "",
    configPath: "",
    lastCheckedAt: "",
    isBusy: false,
  },
};

function escapeHtml(value) {
  return String(value ?? "")
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;")
    .replaceAll("'", "&#39;");
}

function formatTime(value) {
  if (!value) return "未检测";
  const date = new Date(value);
  if (Number.isNaN(date.getTime())) return value;
  return date.toLocaleString("zh-CN", { hour12: false });
}

function statusTone(status) {
  switch (status) {
    case "online":
      return "online";
    case "offline":
    case "login_failed":
    case "config_error":
      return "offline";
    case "connecting":
    case "checking":
      return "pending";
    default:
      return "neutral";
  }
}

function statusLabel(status) {
  switch (status) {
    case "online":
      return "已联网";
    case "offline":
      return "未联网";
    case "login_failed":
      return "登录失败";
    case "config_error":
      return "配置异常";
    case "connecting":
      return "正在联网";
    case "checking":
      return "正在检测";
    case "saved":
      return "已保存";
    default:
      return "等待配置";
  }
}

function showModal(modal) {
  ui.modal = modal;
  render();
}

function closeModal() {
  ui.modal = null;
  render();
}

function renderModal() {
  if (!ui.modal) return "";

  const cancelButton = ui.modal.cancelText
    ? `<button type="button" id="modal-cancel" class="ghost">${escapeHtml(ui.modal.cancelText)}</button>`
    : "";

  return `
    <div class="modal-overlay" id="modal-overlay">
      <div class="modal-card panel" role="dialog" aria-modal="true" aria-labelledby="modal-title">
        <div class="modal-copy">
          <p class="eyebrow">${escapeHtml(ui.modal.eyebrow || "提示")}</p>
          <h3 id="modal-title">${escapeHtml(ui.modal.title)}</h3>
          <p>${escapeHtml(ui.modal.message)}</p>
        </div>
        <div class="modal-actions">
          ${cancelButton}
          <button type="button" id="modal-confirm" class="${ui.modal.confirmTone || "primary"}">${escapeHtml(ui.modal.confirmText || "确定")}</button>
        </div>
      </div>
    </div>
  `;
}

function renderConfigForm() {
  const title = ui.state.hasConfig ? "修改账号密码" : "首次配置";
  const accountValue = escapeHtml(ui.form.account || ui.state.account);
  const buttonText = ui.pending ? "处理中..." : "保存账号密码";
  return `
    <section class="panel form-panel">
      <div class="panel-header form-header">
        <p class="eyebrow">Campus Portal</p>
        <h2>${title}</h2>
        <p class="panel-copy">保存后的账号密码会加密存储，并在应用启动后自动尝试校园网认证。</p>
      </div>

      <div class="form-intro">
        <div class="form-intro-badge">
          <span class="status-dot status-dot-static"></span>
          <strong>配置向导</strong>
        </div>
        <p>填写校园网账号和密码后，应用会立即尝试联网，并保留当前配置用于下次启动。</p>
      </div>

      <form id="config-form" class="form-grid">
        <label class="field">
          <span>校园网账号</span>
          <input id="account-input" name="account" type="text" autocomplete="username" value="${accountValue}" placeholder="请输入校园网账号">
        </label>
        <label class="field">
          <span>校园网密码</span>
          <input id="password-input" name="password" type="password" autocomplete="current-password" placeholder="请输入校园网密码">
        </label>
        <div class="form-actions">
          <button type="submit" class="primary" ${ui.pending ? "disabled" : ""}>${buttonText}</button>
          ${ui.state.hasConfig ? `<button type="button" id="cancel-edit" class="secondary" ${ui.pending ? "disabled" : ""}>取消</button>` : ""}
        </div>
        ${ui.error ? `<p class="inline-error">${escapeHtml(ui.error)}</p>` : ""}
      </form>
    </section>
  `;
}

function renderDashboard() {
  const tone = statusTone(ui.state.status);
  const statusMessage = ui.state.statusMessage || "等待下一次检测。";
  const portalMessage = ui.state.portalMessage || "暂无门户返回信息";
  return `
    <section class="hero panel">
      <div class="hero-copy">
        <p class="eyebrow">CampusNetGUI</p>
        <h1>SZU宿舍校园网自动登录</h1>
        <p class="subtitle">本地保存用户账号密码，开机自动联网，解决每次开机都要手动到网站输入账号密码联网的烦恼</p>
      </div>

      <div class="hero-status status-${tone}">
        <span class="status-dot"></span>
        <div>
          <strong>${statusLabel(ui.state.status)}</strong>
          <p>${escapeHtml(statusMessage)}</p>
        </div>
      </div>
    </section>

    <section class="dashboard-grid">
      <article class="panel metrics-panel">
        <div class="panel-header">
          <p class="eyebrow">Overview</p>
          <h2>当前状态</h2>
        </div>

        <div class="metric-list">
          <div class="metric-card">
            <span>校园网账号</span>
            <strong>${escapeHtml(ui.state.account || "未配置")}</strong>
          </div>
          <div class="metric-card">
            <span>最近 IP</span>
            <strong>${escapeHtml(ui.state.lastIP || "未检测")}</strong>
          </div>
          <div class="metric-card">
            <span>最近检查</span>
            <strong>${escapeHtml(formatTime(ui.state.lastCheckedAt))}</strong>
          </div>
          <div class="metric-card">
            <span>开机自启</span>
            <strong>${ui.state.autoStartInstalled ? "已安装" : "未安装"}</strong>
          </div>
        </div>

        <div class="message-stack">
          <div class="message-card">
            <span>状态消息</span>
            <p>${escapeHtml(statusMessage)}</p>
          </div>
          <div class="message-card">
            <span>门户响应</span>
            <p>${escapeHtml(portalMessage)}</p>
          </div>
        </div>
      </article>

      <article class="panel actions-panel">
        <div class="panel-header">
          <p class="eyebrow">Actions</p>
          <h2>快速操作</h2>
        </div>

        <div class="action-group">
          <button id="connect-now" class="primary wide" ${ui.pending ? "disabled" : ""}>立即联网</button>
          <button id="recheck-connectivity" class="secondary wide" ${ui.pending ? "disabled" : ""}>重新检测联网状态</button>
          <button id="open-dorm-login" class="ghost wide" ${ui.pending ? "disabled" : ""}>打开宿舍校园网登录页</button>
          <button id="edit-config" class="ghost wide" ${ui.pending ? "disabled" : ""}>修改账号密码</button>
          <button id="clear-config" class="ghost wide danger" ${ui.pending ? "disabled" : ""}>清除配置</button>
        </div>

        <label class="toggle-row" for="autostart-toggle">
          <div class="toggle-copy">
            <span>开机自动运行</span>
            <p>系统登录后自动启动本软件，并按当前已保存配置尝试联网。</p>
          </div>
          <span class="toggle-control">
            <input id="autostart-toggle" type="checkbox" ${ui.state.autoStartEnabled ? "checked" : ""} ${ui.pending ? "disabled" : ""}>
            <span class="toggle-slider" aria-hidden="true"></span>
          </span>
        </label>

        <div class="path-box">
          <span>配置文件路径</span>
          <code>${escapeHtml(ui.state.configPath || "未创建")}</code>
        </div>
      </article>
    </section>
  `;
}

function render() {
  appRoot.innerHTML = `
    <main class="shell">
      <section class="backdrop"></section>
      <section class="content">
        ${ui.editing || !ui.state.hasConfig ? renderConfigForm() : renderDashboard()}
      </section>
      ${renderModal()}
    </main>
  `;

  bindEvents();
}

function bindEvents() {
  const configForm = document.querySelector("#config-form");
  if (configForm) {
    configForm.addEventListener("submit", handleSave);
  }

  const cancelEdit = document.querySelector("#cancel-edit");
  if (cancelEdit) {
    cancelEdit.addEventListener("click", () => {
      ui.editing = false;
      ui.error = "";
      ui.form.password = "";
      render();
    });
  }

  const connectNow = document.querySelector("#connect-now");
  if (connectNow) {
    connectNow.addEventListener("click", async () => {
      if (ui.state.status === "online") {
        showModal({
          eyebrow: "联网状态",
          title: "当前已经联网成功",
          message: "不需要重新联网，可以直接继续使用网络。",
          confirmText: "我知道了",
          confirmTone: "primary",
        });
        return;
      }
      await runAction(() => ConnectNow());
    });
  }

  const recheckConnectivity = document.querySelector("#recheck-connectivity");
  if (recheckConnectivity) {
    recheckConnectivity.addEventListener("click", async () => {
      await runAction(() => RecheckConnectivity());
    });
  }

  const editConfig = document.querySelector("#edit-config");
  if (editConfig) {
    editConfig.addEventListener("click", () => {
      ui.editing = true;
      ui.error = "";
      ui.form.account = ui.state.account;
      ui.form.password = "";
      render();
    });
  }

  const openDormLogin = document.querySelector("#open-dorm-login");
  if (openDormLogin) {
    openDormLogin.addEventListener("click", () => {
      BrowserOpenURL("http://172.30.255.42/");
    });
  }

  const clearConfig = document.querySelector("#clear-config");
  if (clearConfig) {
    clearConfig.addEventListener("click", () => {
      showModal({
        eyebrow: "清除配置",
        title: "确定要清除已保存配置吗？",
        message: "这会删除已保存的校园网账号密码，并关闭当前开机自启配置。",
        confirmText: "确认清除",
        cancelText: "取消",
        confirmTone: "danger-fill",
        onConfirm: async () => {
          await runAction(() => ClearConfig(), { exitEdit: true });
        },
      });
    });
  }

  const autoStartToggle = document.querySelector("#autostart-toggle");
  if (autoStartToggle) {
    autoStartToggle.addEventListener("change", async (event) => {
      const nextValue = event.target.checked;
      await runAction(() => UpdateAutoStart(nextValue));
    });
  }

  const modalOverlay = document.querySelector("#modal-overlay");
  if (modalOverlay) {
    modalOverlay.addEventListener("click", (event) => {
      if (event.target === modalOverlay) {
        closeModal();
      }
    });
  }

  const modalCancel = document.querySelector("#modal-cancel");
  if (modalCancel) {
    modalCancel.addEventListener("click", closeModal);
  }

  const modalConfirm = document.querySelector("#modal-confirm");
  if (modalConfirm) {
    modalConfirm.addEventListener("click", async () => {
      const handler = ui.modal?.onConfirm;
      closeModal();
      if (handler) {
        await handler();
      }
    });
  }
}

async function handleSave(event) {
  event.preventDefault();

  const hadConfigBefore = ui.state.hasConfig;
  const account = document.querySelector("#account-input")?.value?.trim() ?? "";
  const password = document.querySelector("#password-input")?.value?.trim() ?? "";
  ui.form.account = account;
  ui.form.password = "";

  if (!account || !password) {
    ui.error = "账号和密码不能为空。";
    render();
    return;
  }

  if (ui.pending) return;
  ui.pending = true;
  ui.error = "";
  render();

  try {
    await SaveConfig(account, password);
    const nextState = await ConnectNow();
    ui.state = nextState;

    if (nextState.status === "online") {
      ui.editing = false;
      ui.error = "";
    } else {
      ui.editing = true;
      ui.error = nextState.statusMessage || "校园网登录失败，请检查账号和密码。";
      if (!hadConfigBefore) {
        ui.state = await ClearConfig();
        ui.form.account = account;
      }
    }
  } catch (error) {
    ui.editing = true;
    ui.error = error?.message ?? String(error);
  } finally {
    ui.pending = false;
    render();
  }
}

async function runAction(action, options = {}) {
  if (ui.pending) return;

  ui.pending = true;
  ui.error = "";
  render();

  try {
    const nextState = await action();
    if (nextState) {
      ui.state = nextState;
    }
    if (options.exitEdit) {
      ui.editing = false;
    }
  } catch (error) {
    ui.error = error?.message ?? String(error);
  } finally {
    ui.pending = false;
    render();
  }
}

async function bootstrap() {
  EventsOn("state-changed", (nextState) => {
    ui.state = nextState;
    render();
  });

  try {
    ui.state = await GetAppState();
  } catch (error) {
    ui.error = error?.message ?? String(error);
  }
  render();
}

bootstrap();
