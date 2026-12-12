// Nginx 原生读体超时会直接断开连接，留出余量先向客户端发送 JSON。
async function check(r) {
    if (!r.headersIn['Content-Length'] && !r.headersIn['Transfer-Encoding']) {
        return;
    }
    const limit = Number(r.variables.upload_idle_ms);
    if (!isFinite(limit) || limit <= 0) {
        r.return(503);
        return;
    }
    let length = r.variables.request_length;
    let last = Date.now();
    let timer = setTimeout(checkProgress, Math.min(limit, 200));

    function checkProgress() {
        const now = Date.now();
        const received = r.variables.request_length;
        if (received !== length) {
            length = received;
            last = now;
        }
        const remaining = limit - (now - last);
        if (remaining > 0) {
            timer = setTimeout(checkProgress, Math.min(remaining, 200));
            return;
        }
        timer = null;
        r.headersOut['Content-Type'] = 'application/json';
        r.return(408, '{"error":{"type":"invalid_request_error","code":"request_timeout","message":"request timeout","param":null}}');
    }

    try {
        await r.readRequestArrayBuffer();
    } catch (err) {
        // 已发送超时响应或由 Nginx 判定超限时，不再生成第二个响应。
        if (timer !== null && !r.status) {
            r.return(503);
        }
    } finally {
        if (timer !== null) {
            clearTimeout(timer);
        }
    }
}

export default {check};
