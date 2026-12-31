// 只读旁路：在页面自身脚本之前挂上 fetch / XMLHttpRequest 响应监听。
// 只在斗鱼/B站关注页上工作，只收同源且路径像关注接口的响应，按房间号去重累积在
// globalThis.__mygoFollowCapture，供 follow_page.js 读取时取走。这里不发送请求、
// 不改写响应、不读取 Cookie 或页面存储。
(function () {
    if (globalThis.__mygoFollowCapture) return;
    const store = globalThis.__mygoFollowCapture = { rows: {}, keys: [], responses: 0, meta: null };

    function platform() {
        const origin = location.origin, path = location.pathname, hash = location.hash;
        if (origin === "https://link.bilibili.com" &&
            /^\/p\/center\/index\/?$/.test(path) &&
            /^#\/user-center\/follow(?:[/?]|$)/.test(hash)) return "bilibili";
        if (origin === "https://www.douyu.com" && /^\/directory\/myFollow\/?$/.test(path)) return "douyu";
        return "";
    }

    function absolute(raw) {
        raw = String(raw || "");
        if (/^https?:\/\//i.test(raw)) return raw;
        if (raw.indexOf("//") === 0) return "https:" + raw;
        if (raw.charAt(0) === "/") return location.origin + raw;
        return "";
    }

    // 只认本人平台域名内、路径里带 follow 的接口，排除推荐、猜你喜欢之类的旁路数据。
    function followRequest(raw) {
        const url = absolute(raw);
        if (!url) return null;
        const m = url.match(/^https:\/\/([^\/?#]+)([^?#]*)/i);
        if (!m) return null;
        const p = platform();
        const host = m[1].toLowerCase();
        if (host.indexOf("@") >= 0 || host.indexOf(":") >= 0) return null;
        if (p === "bilibili" && !(host === "bilibili.com" || host.endsWith(".bilibili.com"))) return null;
        if (p === "douyu" && !(host === "douyu.com" || host.endsWith(".douyu.com"))) return null;
        const path = m[2].toLowerCase();
        if (path.indexOf("follow") < 0) return null;
        if (/recommend|guess|similar|rank|hotlist/.test(path)) return null;
        return url;
    }

    function cleanName(raw) {
        if (typeof raw !== "string") return "";
        return raw.replace(/\s+/g, " ").trim().slice(0, 80);
    }

    function validID(p, id) {
        id = String(id == null ? "" : id).trim();
        if (!id || id === "0") return "";
        if (p === "bilibili") return /^[1-9]\d{0,15}$/.test(id) ? id : "";
        return /^[A-Za-z0-9_]{1,40}$/.test(id) ? id : "";
    }

    function add(p, rawID, rawName) {
        const id = validID(p, rawID);
        if (!id) return;
        const key = p + ":" + id;
        if (store.rows[key]) {
            if (!store.rows[key].anchor && rawName) store.rows[key].anchor = cleanName(rawName);
            return;
        }
        if (store.keys.length >= 1000) return;
        store.rows[key] = { id: id, anchor: cleanName(rawName) };
        store.keys.push(key);
    }

    const roomIDKeys = ["roomid", "roomId", "room_id"];
    const ridKeys = ["rid"];
    const nameKeys = ["uname", "nickname", "anchorName", "anchor_name", "userName", "user_name", "name", "title"];

    function nameOf(value) {
        for (let i = 0; i < nameKeys.length; i++) {
            const v = value[nameKeys[i]];
            if (typeof v === "string" && v.trim()) return v;
        }
        return "";
    }

    function scan(p, value, depth, budget) {
        if (value == null || typeof value !== "object" || depth > 6 || budget.n <= 0) return;
        if (Array.isArray(value)) {
            for (let i = 0; i < value.length && budget.n > 0; i++) scan(p, value[i], depth + 1, budget);
            return;
        }
        budget.n--;
        let id = "";
        for (let i = 0; i < roomIDKeys.length; i++) {
            const v = value[roomIDKeys[i]];
            if (typeof v === "number" || typeof v === "string") { id = String(v); break; }
        }
        let name = nameOf(value);
        if (!id && name) {
            // 斗鱼接口有的条目用 rid 命名房间号；没有主播名时宁可跳过，避免把无关字段当房间号。
            for (let i = 0; i < ridKeys.length; i++) {
                const v = value[ridKeys[i]];
                if (typeof v === "number" || typeof v === "string") { id = String(v); break; }
            }
        }
        // 斗鱼混排接口里常有带 roomid 但没有主播名的无关字段，无主播名一律丢弃。
        if (id && (p !== "douyu" || name)) add(p, id, name);
        for (const k in value) {
            if (!Object.prototype.hasOwnProperty.call(value, k)) continue;
            const v = value[k];
            if (v && typeof v === "object") scan(p, v, depth + 1, budget);
        }
    }

    const metaFields = {
        page: ["page", "pageNo", "pageNum", "page_no", "page_num", "currentPage", "curPage"],
        totalPage: ["totalPage", "total_page", "pageCount", "page_count", "totalPages", "total_pages"],
        total: ["total", "totalCount", "total_count", "totalNum", "total_num", "count"],
        ps: ["ps", "pageSize", "page_size", "size", "limit"]
    };

    // 从分页响应里找当前页/总页数/总数/页大小，供页面内自动同步翻页使用。
    function scanMeta(data) {
        const found = {};
        const budget = { n: 400 };
        function walk(v, depth) {
            if (v == null || typeof v !== "object" || depth > 3 || budget.n <= 0) return;
            if (Array.isArray(v)) {
                for (let i = 0; i < v.length && i < 20 && budget.n > 0; i++) walk(v[i], depth + 1);
                return;
            }
            budget.n--;
            for (const field in metaFields) {
                if (found[field] != null) continue;
                const names = metaFields[field];
                for (let i = 0; i < names.length; i++) {
                    const x = v[names[i]];
                    if (typeof x === "number" && isFinite(x) && x >= 0) { found[field] = x; break; }
                    if (typeof x === "string" && /^\d+$/.test(x)) { found[field] = parseInt(x, 10); break; }
                }
            }
            for (const k in v) {
                if (!Object.prototype.hasOwnProperty.call(v, k)) continue;
                const child = v[k];
                if (child && typeof child === "object") walk(child, depth + 1);
            }
        }
        walk(data, 0);
        return found;
    }

    function pageFromURL(url) {
        const m = String(url || "").match(/[?&](?:page|pn|pageNum|page_no|pageNo)=([0-9]+)/);
        return m ? parseInt(m[1], 10) : 0;
    }

    function recordMeta(p, rawURL, data, method) {
        if (!followRequest(rawURL)) return;
        const found = scanMeta(data);
        let page = found.page || pageFromURL(rawURL) || 0;
        let totalPage = found.totalPage || 0;
        if (!totalPage && found.total && found.ps) totalPage = Math.ceil(found.total / found.ps);
        if (totalPage > 50) totalPage = 50;
        const prev = store.meta;
        // 已有分页元信息时，不让缺少页码或缺少分页信息的响应（如 -412 风控/未登录错误体）覆盖它。
        if (prev && prev.platform === p && prev.url && prev.totalPage > 1 && (!page || !totalPage)) return;
        store.meta = {
            platform: p,
            url: String(rawURL),
            method: (method || "GET").toUpperCase(),
            page: page || 1,
            totalPage: totalPage,
            total: found.total || 0,
            ps: found.ps || 0
        };
    }

    function ingestData(rawURL, data, method) {
        const p = platform();
        if (!p || data == null || typeof data !== "object") return;
        if (!followRequest(rawURL)) return;
        store.responses++;
        recordMeta(p, rawURL, data, method);
        scan(p, data, 0, { n: 4000 });
    }

    function ingest(rawURL, text, method) {
        const p = platform();
        if (!p || typeof text !== "string" || text.length > (4 << 20)) return;
        if (!followRequest(rawURL)) return;
        const head = text.replace(/^\s+/, "").charAt(0);
        if (head !== "{" && head !== "[") return;
        let data;
        try { data = JSON.parse(text); } catch (e) { return; }
        store.responses++;
        recordMeta(p, rawURL, data, method);
        scan(p, data, 0, { n: 4000 });
    }
    store.ingest = ingest;
    store.ingestData = ingestData;

    if (typeof globalThis.fetch === "function") {
        const origFetch = globalThis.fetch;
        globalThis.fetch = function (input) {
            const res = origFetch.apply(this, arguments);
            try {
                const raw = typeof input === "string" ? input :
                    input && typeof input.url === "string" ? input.url : "";
                const method = input && typeof input === "object" && input.method ? String(input.method) : "GET";
                if (platform() && followRequest(raw) && res && typeof res.then === "function") {
                    return res.then(function (r) {
                        try {
                            const copy = r && typeof r.clone === "function" ? r.clone() : r;
                            if (copy && typeof copy.text === "function") {
                                copy.text().then(function (t) { ingest(raw, t, method); }, function () {});
                            }
                        } catch (e) {}
                        return r;
                    });
                }
            } catch (e) {}
            return res;
        };
    }

    if (globalThis.XMLHttpRequest && globalThis.XMLHttpRequest.prototype) {
        const proto = globalThis.XMLHttpRequest.prototype;
        const origOpen = proto.open, origSend = proto.send;
        proto.open = function (method, url) {
            this.__mygoFollowURL = String(url == null ? "" : url);
            this.__mygoFollowMethod = String(method == null ? "GET" : method).toUpperCase();
            return origOpen.apply(this, arguments);
        };
        proto.send = function () {
            const xhr = this;
            try {
                xhr.addEventListener("load", function () {
                    try {
                        const url = xhr.responseURL || xhr.__mygoFollowURL;
                        const type = xhr.responseType || "";
                        if (type === "json") {
                            if (xhr.response != null) ingestData(url, xhr.response, xhr.__mygoFollowMethod);
                            return;
                        }
                        if (type && type !== "text") return;
                        ingest(url, xhr.responseText, xhr.__mygoFollowMethod);
                    } catch (e) {}
                });
            } catch (e) {}
            return origSend.apply(this, arguments);
        };
    }

    // 首屏内嵌状态里只有名字带 follow 的子树才会被扫到，避免把推荐列表当成关注。
    function scanInitial(root) {
        const p = platform();
        if (!p || !root || typeof root !== "object") return;
        const budget = { n: 4000 };
        function walk(v, inFollow, depth) {
            if (v == null || typeof v !== "object" || depth > 8 || budget.n <= 0) return;
            if (Array.isArray(v)) {
                for (let i = 0; i < v.length && budget.n > 0; i++) {
                    if (inFollow) scan(p, v[i], 0, budget);
                    else walk(v[i], false, depth + 1);
                }
                return;
            }
            for (const k in v) {
                if (!Object.prototype.hasOwnProperty.call(v, k)) continue;
                walk(v[k], inFollow || /follow/i.test(k), depth + 1);
            }
        }
        walk(root, false, 0);
    }
    store.scanInitial = scanInitial;

    function drainInitial() {
        for (const name of ["__INITIAL_STATE__", "__NUXT__", "__PRELOADED_STATE__", "__NEXT_DATA__"]) {
            try {
                if (globalThis[name]) scanInitial(globalThis[name]);
            } catch (e) {}
        }
    }
    try {
        if (document && document.readyState === "loading" && typeof document.addEventListener === "function") {
            document.addEventListener("DOMContentLoaded", drainInitial);
        } else {
            drainInitial();
        }
    } catch (e) {}
})();
