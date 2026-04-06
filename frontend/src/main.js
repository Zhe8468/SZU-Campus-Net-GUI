import "./style.css";
import "./app.css";

import { ClearConfig, ConnectNow, GetAppState, LogoutNow, SaveConfig, UpdateAutoStart } from "../wailsjs/go/main/App";
import { BrowserOpenURL, EventsOn } from "../wailsjs/runtime/runtime";

const appRoot = document.querySelector("#app");
const appVersion = "v1.0.3";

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
    statusMessage: "请输入校园网账号密码。",
    portalMessage: "",
    configPath: "",
    lastCheckedAt: "",
    networkCooldownUntil: "",
    isBusy: false,
  },
};

let cooldownTickerStarted = false;
let lastRenderedCooldownSeconds = 0;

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

function getCooldownRemainingMs() {
  if (!ui.state.networkCooldownUntil) return 0;
  const until = new Date(ui.state.networkCooldownUntil);
  if (Number.isNaN(until.getTime())) return 0;
  return Math.max(0, until.getTime() - Date.now());
}

function getCooldownRemainingSeconds() {
  const remainingMs = getCooldownRemainingMs();
  return remainingMs > 0 ? Math.ceil(remainingMs / 1000) : 0;
}

function getCooldownErrorMessage() {
  const seconds = getCooldownRemainingSeconds();
  return seconds > 0 ? `频繁操作可能会触发校园网503错误,请等待${seconds}秒后操作` : "";
}

function isProcessing() {
  return ui.pending || ui.state.isBusy;
}

function isNetworkCooldownActive() {
  return getCooldownRemainingSeconds() > 0;
}

function isNetworkActionDisabled() {
  return isProcessing() || isNetworkCooldownActive();
}

function renderCooldownHint() {
  const seconds = getCooldownRemainingSeconds();
  if (!seconds || isProcessing()) return "";
  return `<p class="cooldown-hint">频繁操作可能会触发校园网503错误,请等待${seconds}秒</p>`;
}

function renderActionLockHint() {
	if (isProcessing()) {
    return `<p class="action-lock-hint action-lock-hint-busy">正在处理网络请求，请稍候…</p>`;
  }

  const seconds = getCooldownRemainingSeconds();
  if (!seconds) return "";

  return `<p class="action-lock-hint action-lock-hint-cooldown">频繁操作可能会触发校园网503错误,请等待${seconds}秒后操作</p>`;
}

function renderFormActionHint() {
  if (isProcessing()) {
    return `<p class="action-lock-hint action-lock-hint-busy">${escapeHtml(ui.state.statusMessage || "正在处理网络请求，请稍候…")}</p>`;
  }

  const seconds = getCooldownRemainingSeconds();
  if (!seconds) return "";

  return `<p class="action-lock-hint action-lock-hint-cooldown">频繁操作可能会触发校园网503错误,请等待${seconds}秒后操作</p>`;
}

function networkButtonLabel(idleLabel, busyLabel) {
  if (isProcessing()) return busyLabel;
  const seconds = getCooldownRemainingSeconds();
  if (seconds > 0) {
    return `${idleLabel}（${seconds}s）`;
  }
  return idleLabel;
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
      return "请求失败";
    case "config_error":
      return "配置异常";
    case "connecting":
      return "正在联网";
    case "checking":
      return "正在处理";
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
  const networkDisabled = isNetworkActionDisabled();
  const editDisabled = isProcessing();
  const title = ui.state.hasConfig ? "修改账号密码" : "首次配置";
  const accountValue = escapeHtml(ui.form.account || ui.state.account);
  const buttonText = networkButtonLabel("保存账号密码", "处理中...");

  return `
    <section class="panel form-panel">
      <div class="panel-header form-header">
        <p class="eyebrow">Campus Portal</p>
        <h2>${title}</h2>
        <p class="panel-copy">保存前会先做一次重新认证校验，只有新账号密码能正常联网时才会覆盖本地配置。</p>
      </div>

      <div class="form-intro">
        <div class="form-intro-badge">
          <span class="status-dot status-dot-static"></span>
          <strong>配置向导</strong>
        </div>
        <p>填写校园网账号和密码后，应用会先注销当前会话，再用新账号密码重新认证；校验通过后才会保存。</p>
        ${renderCooldownHint()}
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
        ${renderFormActionHint()}
        <div class="form-actions">
          <button type="submit" class="primary" ${networkDisabled ? "disabled" : ""}>${buttonText}</button>
          ${ui.state.hasConfig ? `<button type="button" id="cancel-edit" class="secondary" ${editDisabled ? "disabled" : ""}>取消</button>` : ""}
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
  const networkDisabled = isNetworkActionDisabled();
  const localDisabled = isProcessing();

  return `
    <section class="hero panel">
      <div class="hero-copy">
        <p class="eyebrow">CampusNetGUI</p>
        <h1>SZU 宿舍校园网自动登录</h1>
        <p class="subtitle">本地保存账号密码，启动后自动尝试联网，省去每次开机手动打开网页登录的步骤。</p>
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
          <div class="message-card version-card">
            <span>软件版本</span>
            <p>${escapeHtml(appVersion)}</p>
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

        ${renderActionLockHint()}

        <div class="action-group">
          <button id="connect-now" class="primary wide" ${networkDisabled ? "disabled" : ""}>${escapeHtml(networkButtonLabel("立即联网", "正在联网..."))}</button>
          <button id="logout-now" class="ghost wide" ${networkDisabled ? "disabled" : ""}>${escapeHtml(networkButtonLabel("注销登录", "正在注销..."))}</button>
          <button id="open-dorm-login" class="ghost wide" ${localDisabled ? "disabled" : ""}>打开宿舍校园网登录页</button>
          <button id="edit-config" class="ghost wide" ${localDisabled ? "disabled" : ""}>修改账号密码</button>
          <button id="clear-config" class="ghost wide danger" ${localDisabled ? "disabled" : ""}>清除配置</button>
        </div>

        <label class="toggle-row" for="autostart-toggle">
          <div class="toggle-copy">
            <span>开机自动运行</span>
            <p>系统登录后自动启动本软件，并按当前已保存配置尝试联网。</p>
          </div>
          <span class="toggle-control">
            <input id="autostart-toggle" type="checkbox" ${ui.state.autoStartEnabled ? "checked" : ""} ${localDisabled ? "disabled" : ""}>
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
      if (isProcessing()) return;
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
      await runAction(() => ConnectNow(), { network: true });
    });
  }

  const logoutNow = document.querySelector("#logout-now");
  if (logoutNow) {
    logoutNow.addEventListener("click", async () => {
      await runAction(() => LogoutNow(), { network: true });
    });
  }

  const editConfig = document.querySelector("#edit-config");
  if (editConfig) {
    editConfig.addEventListener("click", () => {
      if (isProcessing()) return;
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
      if (isProcessing()) return;
      BrowserOpenURL("http://172.30.255.42/");
    });
  }

  const clearConfig = document.querySelector("#clear-config");
  if (clearConfig) {
    clearConfig.addEventListener("click", () => {
      if (isProcessing()) return;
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
      if (isProcessing()) return;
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

  const account = document.querySelector("#account-input")?.value?.trim() ?? "";
  const password = document.querySelector("#password-input")?.value?.trim() ?? "";
  ui.form.account = account;
  ui.form.password = "";

  if (!account || !password) {
    ui.error = "账号和密码不能为空。";
    render();
    return;
  }

  if (isNetworkActionDisabled()) {
    ui.error = getCooldownErrorMessage() || "当前正在处理请求。";
    render();
    return;
  }

  ui.pending = true;
  ui.error = "";
  render();

  try {
    const nextState = await SaveConfig(account, password);
    ui.state = nextState;
    ui.editing = false;
    ui.error = "";
  } catch (error) {
    ui.editing = true;
    ui.error = error?.message ?? String(error);
  } finally {
    ui.pending = false;
    render();
  }
}

async function runAction(action, options = {}) {
  if (options.network && isNetworkActionDisabled()) {
    ui.error = getCooldownErrorMessage() || "当前正在处理请求。";
    render();
    return;
  }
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

function startCooldownTicker() {
  if (cooldownTickerStarted) return;
  cooldownTickerStarted = true;

  setInterval(() => {
    if (ui.pending || !ui.state.networkCooldownUntil) return;

    const seconds = getCooldownRemainingSeconds();
    if (seconds !== lastRenderedCooldownSeconds) {
      lastRenderedCooldownSeconds = seconds;
      render();
    }
  }, 1000);
}

async function bootstrap() {
  EventsOn("state-changed", (nextState) => {
    ui.state = nextState;
    lastRenderedCooldownSeconds = getCooldownRemainingSeconds();
    render();
  });

  startCooldownTicker();

  try {
    ui.state = await GetAppState();
    lastRenderedCooldownSeconds = getCooldownRemainingSeconds();
  } catch (error) {
    ui.error = error?.message ?? String(error);
  }
  render();
}

bootstrap();
