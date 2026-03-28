/**
 * RAG Agent 前端逻辑
 */

const API_BASE = '/api';

const TOOL_NAMES = {
    vector_search: { icon: '📚', label: '知识库检索' },
    web_search:    { icon: '🌐', label: '网络搜索' },
    get_weather:   { icon: '🌤️', label: '天气查询' },
    get_current_time: { icon: '🕐', label: '时间查询' },
    default:       { icon: '🔧', label: '工具调用' }
};

// ============================================================
// 状态
// ============================================================
let DOM = {};
const state = {
    sessionId: localStorage.getItem('rag_session_id') || genId('sess'),
    uploadedFiles: [],
    isLoading: false,
    sidebarOpen: true
};
if (!localStorage.getItem('rag_session_id')) {
    localStorage.setItem('rag_session_id', state.sessionId);
}

function genId(prefix = 'id') {
    return `${prefix}_${Date.now().toString(36)}_${Math.random().toString(36).slice(2, 7)}`;
}

// ============================================================
// marked.js 配置 & 自定义渲染器
// ============================================================
function setupMarked() {
    if (typeof marked === 'undefined') return;

    const renderer = new marked.Renderer();

    // 代码块 - 加语言 header + 复制按钮
    renderer.code = function(code, language, escaped) {
        const lang = (language || '').split(/\s/)[0] || 'text';
        const highlighted = (typeof hljs !== 'undefined' && hljs.getLanguage(lang))
            ? hljs.highlight(code, { language: lang }).value
            : escHtml(code);
        const id = genId('cb');
        return `<div class="code-block-wrap">
            <div class="code-block-header">
                <span class="code-lang">${escHtml(lang)}</span>
                <button class="code-copy-btn" onclick="copyCode('${id}')" id="copybtn-${id}">
                    <svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2">
                        <rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/>
                    </svg>
                    复制
                </button>
            </div>
            <pre><code id="${id}" class="hljs language-${escHtml(lang)}">${highlighted}</code></pre>
        </div>`;
    };

    marked.setOptions({
        renderer,
        breaks: true,
        gfm: true,
    });
}

// ============================================================
// 工具函数
// ============================================================
function escHtml(str) {
    return String(str)
        .replace(/&/g, '&amp;')
        .replace(/</g, '&lt;')
        .replace(/>/g, '&gt;')
        .replace(/"/g, '&quot;');
}

function renderMarkdown(text) {
    if (!text) return '';
    if (typeof marked === 'undefined') {
        return `<p>${escHtml(text).replace(/\n/g, '<br>')}</p>`;
    }
    return marked.parse(text);
}

function showToast(msg, type = 'info', duration = 3000) {
    const icons = { success: '✓', error: '✗', info: 'ℹ' };
    const el = document.createElement('div');
    el.className = `toast ${type}`;
    el.innerHTML = `<span>${icons[type] || 'ℹ'}</span><span>${escHtml(msg)}</span>`;
    DOM.toastContainer.appendChild(el);
    setTimeout(() => el.remove(), duration);
}

function scrollToBottom(smooth = true) {
    DOM.chatMessages.scrollTo({ top: DOM.chatMessages.scrollHeight, behavior: smooth ? 'smooth' : 'auto' });
}

window.copyCode = function(id) {
    const el = document.getElementById(id);
    if (!el) return;
    navigator.clipboard.writeText(el.textContent).then(() => {
        const btn = document.getElementById('copybtn-' + id);
        if (btn) {
            btn.classList.add('copied');
            btn.innerHTML = `<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5"><polyline points="20 6 9 17 4 12"/></svg> 已复制`;
            setTimeout(() => {
                btn.classList.remove('copied');
                btn.innerHTML = `<svg width="13" height="13" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2"><rect x="9" y="9" width="13" height="13" rx="2"/><path d="M5 15H4a2 2 0 0 1-2-2V4a2 2 0 0 1 2-2h9a2 2 0 0 1 2 2v1"/></svg> 复制`;
            }, 2000);
        }
    }).catch(() => showToast('复制失败', 'error'));
};

window.toggleToolDetails = function(id) {
    const wrapper = document.querySelector(`.tool-details-wrapper[data-id="${id}"]`);
    if (wrapper) wrapper.classList.toggle('expanded');
};

window.setExampleQuery = function(text) {
    DOM.messageInput.value = text;
    DOM.messageInput.dispatchEvent(new Event('input'));
    DOM.messageInput.focus();
};

window.removeUploadedFile = function(fileId) {
    state.uploadedFiles = state.uploadedFiles.filter(f => f.id !== fileId);
    renderFileList();
};

// ============================================================
// 主题
// ============================================================
function initTheme() {
    const saved = localStorage.getItem('rag_theme') || 'dark';
    document.documentElement.setAttribute('data-theme', saved);
    updateHljsTheme(saved);
}

function toggleTheme() {
    const cur = document.documentElement.getAttribute('data-theme');
    const next = cur === 'dark' ? 'light' : 'dark';
    document.documentElement.setAttribute('data-theme', next);
    localStorage.setItem('rag_theme', next);
    updateHljsTheme(next);
    showToast(`已切换到${next === 'dark' ? '深色' : '浅色'}主题`, 'info', 2000);
}

function updateHljsTheme(theme) {
    const link = document.getElementById('hljs-theme');
    if (!link) return;
    link.href = theme === 'dark'
        ? 'https://cdn.jsdelivr.net/npm/highlight.js@11.9.0/styles/github-dark.min.css'
        : 'https://cdn.jsdelivr.net/npm/highlight.js@11.9.0/styles/github.min.css';
}

// ============================================================
// 侧边栏
// ============================================================
function openSidebar() {
    state.sidebarOpen = true;
    DOM.sidebar.classList.remove('collapsed');
    localStorage.setItem('rag_sidebar', 'open');
}

function closeSidebar() {
    state.sidebarOpen = false;
    DOM.sidebar.classList.add('collapsed');
    localStorage.setItem('rag_sidebar', 'closed');
}

// ============================================================
// 文件上传
// ============================================================
function initFileUpload() {
    DOM.attachBtn.addEventListener('click', () => DOM.fileInput.click());
    DOM.fileInput.addEventListener('change', async (e) => {
        const files = Array.from(e.target.files);
        for (const f of files) await uploadFile(f);
        DOM.fileInput.value = '';
    });
}

async function uploadFile(file) {
    const validExts = ['.txt', '.md'];
    const ext = '.' + file.name.split('.').pop().toLowerCase();
    if (!validExts.includes(ext)) { showToast('仅支持 .txt 和 .md 文件', 'error'); return; }
    if (file.size > 10 * 1024 * 1024) { showToast('文件不能超过 10MB', 'error'); return; }
    if (state.uploadedFiles.some(f => f.name === file.name)) { showToast(`"${file.name}" 已存在`, 'info'); return; }

    const fileId = genId('file');
    state.uploadedFiles.push({ id: fileId, name: file.name });
    renderFileList();
    showToast(`上传中 "${file.name}"…`, 'info');

    const fd = new FormData();
    fd.append('file', file);
    try {
        const res = await fetch(`${API_BASE}/upload`, { method: 'POST', body: fd });
        const data = await res.json();
        if (data.success) {
            showToast(`✓ "${file.name}" 已添加到知识库`, 'success');
            addSystemMessage(`已索引文档 "${file.name}"，共 ${data.chunks_count || '?'} 个文档块。`);
        } else {
            state.uploadedFiles = state.uploadedFiles.filter(f => f.id !== fileId);
            renderFileList();
            showToast(`上传失败: ${data.message || '未知错误'}`, 'error');
        }
    } catch {
        state.uploadedFiles = state.uploadedFiles.filter(f => f.id !== fileId);
        renderFileList();
        showToast('上传失败：网络错误', 'error');
    }
}

function renderFileList() {
    if (state.uploadedFiles.length === 0) {
        DOM.uploadedFilesList.innerHTML = '<div class="empty-files-hint">尚未上传文档</div>';
        return;
    }
    DOM.uploadedFilesList.innerHTML = state.uploadedFiles.map(f => `
        <div class="file-item">
            <span class="file-item-icon">📄</span>
            <span class="file-item-name" title="${escHtml(f.name)}">${escHtml(f.name)}</span>
            <button class="file-item-remove btn-icon" onclick="removeUploadedFile('${f.id}')" title="移除">
                <svg width="11" height="11" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5">
                    <line x1="18" y1="6" x2="6" y2="18"/><line x1="6" y1="6" x2="18" y2="18"/>
                </svg>
            </button>
        </div>
    `).join('');
}

// ============================================================
// 消息渲染
// ============================================================
function hideWelcome() {
    if (DOM.welcomeMessage) {
        DOM.welcomeMessage.style.display = 'none';
    }
}

function addUserMessage(text) {
    hideWelcome();
    const row = document.createElement('div');
    row.className = 'message-row user';
    row.innerHTML = `<div class="user-bubble">${escHtml(text)}</div>`;
    DOM.chatMessages.appendChild(row);
    scrollToBottom();
}

function addAssistantMessage(content, toolsUsed = [], toolDetails = null, isError = false) {
    hideWelcome();
    const id = genId('msg');
    const renderedMd = renderMarkdown(content);

    let toolBadgesHtml = '';
    if (toolsUsed && toolsUsed.length > 0) {
        const badges = toolsUsed.map(t => {
            const info = TOOL_NAMES[t] || TOOL_NAMES.default;
            return `<span class="tool-badge">${info.icon} ${info.label}</span>`;
        }).join('');
        toolBadgesHtml = `<div class="tool-badges">${badges}</div>`;
    }

    let toolDetailsHtml = '';
    if (toolDetails) {
        const detailId = genId('td');
        const json = typeof toolDetails === 'string' ? toolDetails : JSON.stringify(toolDetails, null, 2);
        toolDetailsHtml = `
            <div class="tool-details-wrapper" data-id="${detailId}">
                <div class="tool-details-toggle" onclick="toggleToolDetails('${detailId}')">
                    <span>查看工具调用详情</span>
                    <svg class="chevron" width="11" height="11" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2.5">
                        <polyline points="6 9 12 15 18 9"/>
                    </svg>
                </div>
                <div class="tool-details-content">${escHtml(json)}</div>
            </div>`;
    }

    const row = document.createElement('div');
    row.className = 'message-row assistant';
    row.setAttribute('data-id', id);
    row.innerHTML = `
        <div class="ai-avatar"></div>
        <div class="ai-content">
            <div class="md-body">${renderedMd}</div>
            ${toolBadgesHtml}
            ${toolDetailsHtml}
        </div>`;
    DOM.chatMessages.appendChild(row);
    scrollToBottom();
    return id;
}

function addSystemMessage(text) {
    const row = document.createElement('div');
    row.className = 'message-row system';
    row.innerHTML = `<div class="system-msg">${escHtml(text)}</div>`;
    DOM.chatMessages.appendChild(row);
    scrollToBottom();
}

function addThinkingMessage() {
    const id = genId('thinking');
    const row = document.createElement('div');
    row.className = 'thinking-row';
    row.setAttribute('data-id', id);
    row.innerHTML = `
        <div class="ai-avatar"></div>
        <div class="thinking-dots"><span></span><span></span><span></span></div>`;
    DOM.chatMessages.appendChild(row);
    scrollToBottom();
    return id;
}

function removeMessage(id) {
    const el = DOM.chatMessages.querySelector(`[data-id="${id}"]`);
    if (el) el.remove();
}

// ============================================================
// 发送消息
// ============================================================
function initInput() {
    DOM.messageInput.addEventListener('input', () => {
        autoResize(DOM.messageInput);
        DOM.sendBtn.disabled = !DOM.messageInput.value.trim() || state.isLoading;
    });

    DOM.messageInput.addEventListener('keydown', e => {
        if (e.key === 'Enter' && !e.shiftKey) {
            e.preventDefault();
            if (!DOM.sendBtn.disabled) sendMessage();
        }
    });

    DOM.sendBtn.addEventListener('click', sendMessage);
}

function autoResize(el) {
    el.style.height = 'auto';
    el.style.height = Math.min(el.scrollHeight, 180) + 'px';
}

function setLoading(v) {
    state.isLoading = v;
    DOM.sendBtn.disabled = v || !DOM.messageInput.value.trim();
    DOM.messageInput.disabled = v;
    if (v) DOM.sendBtn.classList.add('loading');
    else { DOM.sendBtn.classList.remove('loading'); DOM.messageInput.focus(); }
}

// _rawText: rowId → 流式累积的原始 Markdown 文本
const _rawText = {};
// _renderPending: rowId → requestAnimationFrame handle（渲染节流）
const _renderPending = {};

async function sendMessage() {
    const msg = DOM.messageInput.value.trim();
    if (!msg || state.isLoading) return;

    addUserMessage(msg);
    DOM.messageInput.value = '';
    autoResize(DOM.messageInput);
    setLoading(true);

    // 创建空白 AI 消息容器
    const rowId = beginAssistantMessage();

    try {
        const response = await fetch(`${API_BASE}/chat`, {
            method: 'POST',
            headers: { 'Content-Type': 'application/json' },
            body: JSON.stringify({ session_id: state.sessionId, message: msg }),
            signal: AbortSignal.timeout(120000)
        });

        if (!response.ok) {
            throw new Error(`HTTP ${response.status}`);
        }

        const reader = response.body.getReader();
        const decoder = new TextDecoder();
        let buffer = '';

        while (true) {
            const { done, value } = await reader.read();
            if (done) break;

            buffer += decoder.decode(value, { stream: true });

            // 按 \n\n 分割 SSE 事件
            const parts = buffer.split('\n\n');
            buffer = parts.pop(); // 末尾可能不完整，留到下次

            for (const part of parts) {
                if (!part.startsWith('data: ')) continue;
                try {
                    const evt = JSON.parse(part.slice(6));
                    handleStreamEvent(rowId, evt);
                } catch (e) {
                    console.warn('[SSE parse error]', e, part);
                }
            }
        }
    } catch (err) {
        if (err.name === 'TimeoutError') {
            appendErrorToMessage(rowId, '请求超时，请重试');
        } else {
            appendErrorToMessage(rowId, '网络错误：' + err.message);
        }
        console.error('[sendMessage]', err);
    } finally {
        finalizeAssistantMessage(rowId);
        setLoading(false);
        saveToStorage();
    }
}

// ============================================================
// SSE 事件处理
// ============================================================
function handleStreamEvent(rowId, evt) {
    switch (evt.type) {
        case 'tool_start':
            addToolStartIndicator(rowId, evt.payload.tool, evt.payload.args);
            break;
        case 'tool_done':
            markToolIndicatorDone(rowId, evt.payload.tool, evt.payload.success,
                evt.payload.summary, evt.payload.duration_ms);
            break;
        case 'delta':
            appendDeltaToMessage(rowId, evt.payload.content);
            break;
        case 'done':
            setMessageToolsUsed(rowId, evt.payload.tools_used);
            break;
        case 'error':
            appendErrorToMessage(rowId, evt.payload.message);
            break;
    }
}

// ============================================================
// 流式消息 DOM 操作
// ============================================================

/** 创建空白 AI 消息行，返回 rowId */
function beginAssistantMessage() {
    hideWelcome();
    const rowId = genId('msg');
    const row = document.createElement('div');
    row.className = 'message-row assistant';
    row.setAttribute('data-id', rowId);
    row.innerHTML = `
        <div class="ai-avatar"></div>
        <div class="ai-content">
            <div class="tool-process" id="proc-${rowId}"></div>
            <div class="md-body" id="body-${rowId}"></div>
        </div>`;
    DOM.chatMessages.appendChild(row);
    scrollToBottom();
    return rowId;
}

/** 追加文本 delta，节流渲染 Markdown */
function appendDeltaToMessage(rowId, content) {
    if (!_rawText[rowId]) _rawText[rowId] = '';
    _rawText[rowId] += content;

    if (_renderPending[rowId]) return;
    _renderPending[rowId] = requestAnimationFrame(() => {
        const bodyEl = document.getElementById(`body-${rowId}`);
        if (bodyEl) bodyEl.innerHTML = renderMarkdown(_rawText[rowId]);
        delete _renderPending[rowId];
        scrollToBottom();
    });
}

/** 流结束，最终渲染一次并清理 */
function finalizeAssistantMessage(rowId) {
    if (_renderPending[rowId]) {
        cancelAnimationFrame(_renderPending[rowId]);
        delete _renderPending[rowId];
    }
    const bodyEl = document.getElementById(`body-${rowId}`);
    if (bodyEl && _rawText[rowId]) {
        bodyEl.innerHTML = renderMarkdown(_rawText[rowId]);
    }
    // 若未收到任何 delta（纯工具调用无文本），显示占位
    if (bodyEl && !_rawText[rowId] && !bodyEl.innerHTML.trim()) {
        bodyEl.innerHTML = '';
    }
    delete _rawText[rowId];
    scrollToBottom();
}

/** 追加错误提示 */
function appendErrorToMessage(rowId, message) {
    const bodyEl = document.getElementById(`body-${rowId}`);
    if (bodyEl) {
        bodyEl.innerHTML = `<span class="msg-error">⚠ ${escHtml(message)}</span>`;
    }
}

/** 在消息底部追加工具 badge */
function setMessageToolsUsed(rowId, toolsUsed) {
    if (!toolsUsed || !toolsUsed.length) return;
    const row = DOM.chatMessages.querySelector(`[data-id="${rowId}"]`);
    if (!row) return;
    const aiContent = row.querySelector('.ai-content');
    if (!aiContent) return;

    const badges = toolsUsed.map(t => {
        const info = TOOL_NAMES[t] || TOOL_NAMES.default;
        return `<span class="tool-badge">${info.icon} ${info.label}</span>`;
    }).join('');

    const badgeDiv = document.createElement('div');
    badgeDiv.className = 'tool-badges';
    badgeDiv.innerHTML = badges;
    aiContent.appendChild(badgeDiv);
}

// ============================================================
// 工具调用进度指示器
// ============================================================

/** 添加"正在调用工具"条目 */
function addToolStartIndicator(rowId, toolName, args) {
    const procEl = document.getElementById(`proc-${rowId}`);
    if (!procEl) return;

    const info = TOOL_NAMES[toolName] || TOOL_NAMES.default;
    const item = document.createElement('div');
    item.className = 'tool-proc-item running';
    item.setAttribute('data-tool', toolName);
    item.innerHTML = `
        <div class="tool-proc-header">
            <span class="tool-proc-spinner"></span>
            <span class="tool-proc-label">${info.icon} ${info.label}</span>
            <span class="tool-proc-status">运行中…</span>
        </div>`;
    procEl.appendChild(item);
    scrollToBottom();
}

/** 将最近一条 running 的同名工具标记为完成/失败 */
function markToolIndicatorDone(rowId, toolName, success, summary, durationMs) {
    const procEl = document.getElementById(`proc-${rowId}`);
    if (!procEl) return;

    // 找最后一个同名 running 条目
    const items = [...procEl.querySelectorAll(`.tool-proc-item.running[data-tool="${toolName}"]`)];
    const target = items[items.length - 1];
    if (!target) return;

    target.classList.remove('running');
    target.classList.add(success ? 'done' : 'failed');

    const spinnerEl = target.querySelector('.tool-proc-spinner');
    if (spinnerEl) {
        spinnerEl.className = success ? 'tool-proc-icon-done' : 'tool-proc-icon-fail';
        spinnerEl.textContent = success ? '✓' : '✗';
    }

    const statusEl = target.querySelector('.tool-proc-status');
    if (statusEl) {
        const timeStr = durationMs ? ` · ${durationMs}ms` : '';
        statusEl.textContent = `${summary}${timeStr}`;
        statusEl.className = `tool-proc-status ${success ? 'status-done' : 'status-fail'}`;
    }
}

// ============================================================
// 清空 & 本地存储
// ============================================================
function clearChat() {
    state.sessionId = genId('sess');
    localStorage.setItem('rag_session_id', state.sessionId);
    // 移除所有消息行
    DOM.chatMessages.querySelectorAll('.message-row, .thinking-row').forEach(el => el.remove());
    // 清理流式状态
    Object.keys(_rawText).forEach(k => delete _rawText[k]);
    Object.keys(_renderPending).forEach(k => {
        cancelAnimationFrame(_renderPending[k]);
        delete _renderPending[k];
    });
    // 恢复欢迎页
    if (DOM.welcomeMessage) DOM.welcomeMessage.style.display = '';
    localStorage.removeItem('rag_messages');
    showToast('已开启新对话', 'info', 2000);

    // 清除后端 session
    fetch(`${API_BASE}/session`, { method: 'DELETE', headers: { 'Content-Type': 'application/json' },
        body: JSON.stringify({ session_id: state.sessionId }) }).catch(() => {});
}

function saveToStorage() {
    const rows = DOM.chatMessages.querySelectorAll('.message-row:not(.system)');
    const msgs = [];
    rows.forEach(row => {
        if (row.classList.contains('user')) {
            const b = row.querySelector('.user-bubble');
            if (b) msgs.push({ type: 'user', content: b.textContent.trim() });
        } else if (row.classList.contains('assistant')) {
            const b = row.querySelector('.md-body');
            if (b) msgs.push({ type: 'assistant', content: b.textContent.trim() });
        }
    });
    try { localStorage.setItem('rag_messages', JSON.stringify(msgs)); } catch {}
}

function loadFromStorage() {
    try {
        const saved = localStorage.getItem('rag_messages');
        if (!saved) return;
        const msgs = JSON.parse(saved);
        if (!msgs || !msgs.length) return;
        msgs.forEach(m => {
            if (m.type === 'user') addUserMessage(m.content);
            else if (m.type === 'assistant') addAssistantMessage(m.content);
        });
        scrollToBottom(false);
    } catch {}
}

// ============================================================
// 初始化
// ============================================================
function init() {
    DOM = {
        sidebar: document.getElementById('sidebar'),
        sidebarClose: document.getElementById('sidebarClose'),
        sidebarOpen: document.getElementById('sidebarOpen'),
        clearChatBtn: document.getElementById('clearChatBtn'),
        topbarNewChat: document.getElementById('topbarNewChat'),
        toggleThemeBtn: document.getElementById('toggleThemeBtn'),
        chatMessages: document.getElementById('chatMessages'),
        welcomeMessage: document.getElementById('welcomeMessage'),
        uploadedFilesList: document.getElementById('uploadedFilesList'),
        attachBtn: document.getElementById('attachBtn'),
        fileInput: document.getElementById('fileInput'),
        messageInput: document.getElementById('messageInput'),
        sendBtn: document.getElementById('sendBtn'),
        toastContainer: document.getElementById('toastContainer')
    };

    setupMarked();
    initTheme();

    // 侧边栏状态恢复
    const savedSidebar = localStorage.getItem('rag_sidebar');
    if (savedSidebar === 'closed') { DOM.sidebar.classList.add('collapsed'); state.sidebarOpen = false; }

    DOM.sidebarClose.addEventListener('click', closeSidebar);
    DOM.sidebarOpen && DOM.sidebarOpen.addEventListener('click', openSidebar);
    DOM.clearChatBtn.addEventListener('click', clearChat);
    DOM.topbarNewChat && DOM.topbarNewChat.addEventListener('click', clearChat);
    DOM.toggleThemeBtn.addEventListener('click', toggleTheme);

    initFileUpload();
    initInput();
    loadFromStorage();

    DOM.messageInput.focus();
}

document.addEventListener('DOMContentLoaded', init);
