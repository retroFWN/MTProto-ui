// ── API helper ──
function getCsrfToken() {
    const m = document.cookie.match(/(?:^|;\s*)csrf_token=([^;]*)/);
    return m ? decodeURIComponent(m[1]) : '';
}

async function api(url, options = {}) {
    const headers = { 'Content-Type': 'application/json', 'X-CSRF-Token': getCsrfToken(), ...(options.headers || {}) };
    const res = await fetch(url, { credentials: 'same-origin', ...options, headers });

    const rawText = await res.text();
    let data = {};
    if (rawText) {
        try {
            data = JSON.parse(rawText);
        } catch {
            data = { detail: rawText.slice(0, 200) };
        }
    }

    if (res.status === 401 && url !== '/api/login' && window.location.pathname !== '/') {
        window.location.href = '/';
        throw new Error(data.detail || 'Unauthorized');
    }
    if (!res.ok) throw new Error(data.detail || t('error_request_failed'));
    return data;
}

// ── Toast ──
let _toastTimer = null;
function toast(msg, type = 'success') {
    const el = document.getElementById('toast');
    if (!el) return;
    el.textContent = msg;
    el.className = `toast toast-${type} show`;
    if (_toastTimer) clearTimeout(_toastTimer);
    _toastTimer = setTimeout(() => el.classList.remove('show'), 3000);
}

// ── Security ──
function esc(s) {
    if (s === null || s === undefined) return '';
    return String(s).replace(/&/g,'&amp;').replace(/</g,'&lt;').replace(/>/g,'&gt;').replace(/"/g,'&quot;').replace(/'/g,'&#39;');
}

// ── Formatters ──
function formatBytes(bytes) {
    if (!bytes || bytes <= 0 || !Number.isFinite(bytes)) return '0 B';
    const k = 1024;
    const sizes = ['B', 'KB', 'MB', 'GB', 'TB', 'PB'];
    const i = Math.min(Math.floor(Math.log(bytes) / Math.log(k)), sizes.length - 1);
    return parseFloat((bytes / Math.pow(k, i)).toFixed(1)) + ' ' + sizes[i];
}

function formatUptime(seconds) {
    if (!seconds || seconds < 0) return '0m';
    const d = Math.floor(seconds / 86400);
    const h = Math.floor((seconds % 86400) / 3600);
    const m = Math.floor((seconds % 3600) / 60);
    if (d > 0) return `${d}d ${h}h ${m}m`;
    if (h > 0) return `${h}h ${m}m`;
    return `${m}m`;
}

function copyFromAttr(el) {
    if (el && el.dataset && el.dataset.copy !== undefined) {
        copyToClipboard(el.dataset.copy);
    }
}

function copyToClipboard(text) {
    if (navigator.clipboard && window.isSecureContext) {
        navigator.clipboard.writeText(text).then(() => toast(t('copied'))).catch(() => {});
    } else {
        const ta = document.createElement('textarea');
        ta.value = text;
        ta.style.position = 'fixed';
        ta.style.left = '-9999px';
        document.body.appendChild(ta);
        ta.select();
        document.execCommand('copy');
        document.body.removeChild(ta);
        toast(t('copied'));
    }
}

async function logout() {
    try {
        await api('/api/logout', { method: 'POST' });
    } catch { /* ignore */ }
    window.location.href = '/';
}
