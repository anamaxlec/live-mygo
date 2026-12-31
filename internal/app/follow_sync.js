// 页面内自动同步驱动：Go 侧每隔几百毫秒调用一次，每次只完成一小步
// （按已旁路到的分页请求自动拉下一页 / 点击页面分页器下一页 / 平滑滚底）。
// 状态保存在 globalThis.__mygoFollowSync；重复调用幂等，不修改页面数据、不调平台签名接口。
(function () {
    if (globalThis.__mygoFollowSyncReset) {
        globalThis.__mygoFollowSync = null;
        globalThis.__mygoFollowSyncReset = false;
    }
    const bili = location.origin === "https://link.bilibili.com" &&
        /^\/p\/center\/index\/?$/.test(location.pathname) &&
        /^#\/user-center\/follow(?:[/?]|$)/.test(location.hash);
    const douyu = location.origin === "https://www.douyu.com" &&
        /^\/directory\/myFollow\/?$/.test(location.pathname);
    const p = bili ? "bilibili" : douyu ? "douyu" : "";
    const cap = globalThis.__mygoFollowCapture || null;
    const now = function () {
        return typeof globalThis.__mygoFollowNow === "function" ? globalThis.__mygoFollowNow() : Date.now();
    };
    function state() {
        if (!globalThis.__mygoFollowSync) {
            globalThis.__mygoFollowSync = {
                done: false, reason: "", currentPage: 1, totalPage: 0,
                lastAction: 0, lastSig: "", sameRounds: 0, pendingCheck: false,
                pendingSig: "", rounds: 0, fails: 0, inflight: 0, inflightAt: 0
            };
        }
        return globalThis.__mygoFollowSync;
    }
    function capturedCount() {
        if (!cap || !cap.keys) return 0;
        let n = 0;
        for (let i = 0; i < cap.keys.length; i++) {
            if (cap.keys[i].indexOf(p + ":") === 0) n++;
        }
        return n;
    }
    function snap(status, reason) {
        const st = state();
        return JSON.stringify({
            status: status,
            reason: reason || st.reason || "",
            done: !!st.done,
            loggedIn: status === "ready",
            currentPage: st.currentPage || 1,
            totalPage: st.totalPage || 0,
            captured: capturedCount()
        });
    }
    function isLoginPage() {
        try {
            if (/passport|login/i.test(location.hostname) || /\/login/i.test(location.pathname)) return true;
            if (douyu && document.querySelector && document.querySelector(".FollowGuest-wrapper")) return true;
        } catch (e) {}
        return false;
    }
    if (!p) {
        if (isLoginPage()) return snap("login", "need-login");
        return snap("loading", "navigating");
    }
    const st = state();
    if (st.done) return snap("ready", st.reason || "complete");

    function pageHasContent() {
        if (capturedCount() > 0) return true;
        if (cap && cap.meta && cap.meta.platform === p && cap.meta.url) return true;
        const sel = bili ? ".my-favourite .favourite-cards .favourite-card" : ".DyCareLiveListCover, .DyCareLiveRecord";
        try {
            const cards = document.querySelectorAll(sel);
            if (cards && cards.length) return true;
        } catch (e) {}
        return false;
    }
    function nextButton() {
        const selectors = [
            ".vui_pagenation--btn-next", ".vui_pagenation .next", ".bili-page .next",
            ".page-item.next", ".el-pagination .btn-next",
            "button[aria-label*='下一页']", "a[aria-label*='下一页']"
        ];
        for (let i = 0; i < selectors.length; i++) {
            try {
                const el = document.querySelector(selectors[i]);
                if (el) return el;
            } catch (e) {}
        }
        try {
            const els = document.querySelectorAll("button, a, li");
            for (let i = 0; els && i < els.length && i < 400; i++) {
                const t = (els[i].textContent || "").replace(/\s+/g, "");
                if (t === "下一页" || t === "下一页>" || t === "下一页>") return els[i];
            }
        } catch (e) {}
        return null;
    }
    function disabled(el) {
        try {
            if (!el) return true;
            if (el.disabled) return true;
            if (el.getAttribute && el.getAttribute("aria-disabled") === "true") return true;
            if (el.className && /disabled/i.test(String(el.className))) return true;
        } catch (e) {}
        return false;
    }
    function pageFromURL(url) {
        const m = String(url || "").match(/[?&](?:page|pn|pageNum|page_no|pageNo)=([0-9]+)/);
        return m ? parseInt(m[1], 10) : 0;
    }
    function replacePage(url, page) {
        return String(url).replace(/([?&](?:page|pn|pageNum|page_no|pageNo)=)[0-9]+/, "$1" + page);
    }
    // 当前页面内容指纹：旁路捕获数与当前卡片链接集合，用来判断一轮翻页/滚动后是否有新增。
    function signature() {
        let s = String(capturedCount());
        try {
            const sel = bili ? ".my-favourite .favourite-cards .favourite-card a[href]" :
                ".DyCareLiveListCover a[href], .DyCareLiveRecord a[href]";
            const links = document.querySelectorAll(sel);
            if (links && links.length) {
                for (let i = 0; i < links.length && i < 40; i++) s += "," + (links[i].href || "");
            }
        } catch (e) {}
        return s;
    }

    if (!pageHasContent()) {
        st.idleRounds = (st.idleRounds || 0) + 1;
        if (st.idleRounds >= 14) {
            st.done = true;
            st.reason = "empty";
            return snap("ready", "empty");
        }
        return snap("ready", "waiting-list");
    }
    st.idleRounds = 0;

    // B 站：优先复用旁路到的同源关注分页请求，按 380ms 节奏自动拉下一页。
    function biliAPI() {
        const meta = cap && cap.meta && cap.meta.platform === "bilibili" ? cap.meta : null;
        if (!meta || !meta.url || (meta.method && meta.method !== "GET")) return false;
        if (!pageFromURL(meta.url)) return false;
        if (st.fails >= 2) return false;
        const total = Math.min(50, meta.totalPage || 0);
        if (total > 1) st.totalPage = Math.max(st.totalPage || 0, total);
        const metaPage = pageFromURL(meta.url) || meta.page || 1;
        if (metaPage > (st.currentPage || 1)) st.currentPage = metaPage;
        if (!st.totalPage) return false;

        if (st.inflight) {
            if (metaPage >= st.inflight) {
                st.currentPage = Math.max(st.currentPage || 1, metaPage);
                st.inflight = 0;
                st.fails = 0;
            } else if (now() - st.inflightAt > 6000) {
                st.fails++;
                st.inflight = 0;
            } else {
                return true;
            }
        }
        if (metaPage >= st.totalPage) {
            st.done = true;
            st.reason = "complete";
            return true;
        }
        if (metaPage >= 50) {
            st.done = true;
            st.reason = "limit";
            return true;
        }
        if (now() - st.lastAction < 380) return true;
        st.lastAction = now();
        const next = metaPage + 1;
        const url = replacePage(meta.url, next);
        st.inflight = next;
        st.inflightAt = now();
        try {
            fetch(url, { credentials: "include", method: "GET" }).then(function (r) {
                if (!r || r.ok === false) {
                    st.fails++;
                    if (st.inflight === next) st.inflight = 0;
                    return;
                }
                return r.text().then(function (t) {
                    // 接口返回业务错误（如 B 站 -412 风控 / -101 未登录）时按失败处理，不推进页码。
                    var failed = false;
                    try {
                        var body = JSON.parse(t);
                        if (body && typeof body === "object" && !Array.isArray(body) &&
                            typeof body.code === "number" && body.code !== 0) failed = true;
                    } catch (e) {}
                    if (failed) {
                        st.fails++;
                        if (st.inflight === next) st.inflight = 0;
                        return;
                    }
                    if (cap && typeof cap.ingest === "function") {
                        try { cap.ingest(url, t, "GET"); } catch (e) {}
                    }
                    if (st.inflight === next) st.inflight = 0;
                    st.fails = 0;
                }, function () {
                    st.fails++;
                    if (st.inflight === next) st.inflight = 0;
                });
            }, function () {
                st.fails++;
                if (st.inflight === next) st.inflight = 0;
            });
        } catch (e) {
            st.fails++;
            st.inflight = 0;
        }
        return true;
    }

    function stepPager(interval, staleLimit) {
        const sig = signature();
        if (st.pendingCheck) {
            if (sig !== st.pendingSig) st.sameRounds = 0;
            else st.sameRounds++;
            st.pendingCheck = false;
        }
        if (st.sameRounds >= staleLimit) {
            st.done = true;
            st.reason = "stale";
            return;
        }
        if (st.rounds >= 50) {
            st.done = true;
            st.reason = "limit";
            return;
        }
        const btn = nextButton();
        if (!btn) {
            // 找不到下一页按钮不等于已到末页（页面结构可能变化或仍在渲染），多等几轮再收敛。
            st.misses = (st.misses || 0) + 1;
            if (st.misses >= 4) {
                st.done = true;
                st.reason = "stale";
            }
            return;
        }
        st.misses = 0;
        if (disabled(btn)) {
            st.done = true;
            st.reason = "complete";
            return;
        }
        if (now() - st.lastAction < interval) return;
        st.lastAction = now();
        st.rounds++;
        st.pendingCheck = true;
        st.pendingSig = sig;
        st.currentPage = (st.currentPage || 1) + 1;
        try { btn.click(); } catch (e) {}
    }

    function stepDouyu(interval, staleLimit) {
        const sig = signature();
        if (st.pendingCheck) {
            if (sig !== st.pendingSig) st.sameRounds = 0;
            else st.sameRounds++;
            st.pendingCheck = false;
        }
        if (st.sameRounds >= staleLimit) {
            st.done = true;
            st.reason = "stale";
            return;
        }
        if (st.rounds >= 60) {
            st.done = true;
            st.reason = "limit";
            return;
        }
        if (now() - st.lastAction < interval) return;
        st.lastAction = now();
        st.rounds++;
        st.pendingCheck = true;
        st.pendingSig = sig;
        const btn = nextButton();
        if (btn && !disabled(btn)) {
            try { btn.click(); } catch (e) {}
            return;
        }
        try {
            window.scrollBy(0, Math.max(320, Math.round((window.innerHeight || 600) * 0.85)));
        } catch (e) {}
    }

    if (bili) {
        const meta = cap && cap.meta && cap.meta.platform === "bilibili" ? cap.meta : null;
        const metaPage = meta ? (pageFromURL(meta.url) || meta.page || 1) : 0;
        if (metaPage > st.currentPage) st.currentPage = metaPage;
        if (biliAPI()) return snap("ready", "");
        if (st.totalPage && st.totalPage <= 1) {
            st.done = true;
            st.reason = "complete";
            return snap("ready", "complete");
        }
        stepPager(550, 2);
        return snap("ready", "");
    }
    stepDouyu(450, 3);
    return snap("ready", "");
})();
