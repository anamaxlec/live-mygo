// 只读取当前关注页已渲染的卡片、旁路捕获结果与通用直播间链接。返回字段不包含个人主页 UID、Cookie 或页面存储。
const bili = location.origin === "https://link.bilibili.com" &&
    /^\/p\/center\/index\/?$/.test(location.pathname) &&
    /^#\/user-center\/follow(?:[/?]|$)/.test(location.hash);
const douyu = location.origin === "https://www.douyu.com" &&
    /^\/directory\/myFollow\/?$/.test(location.pathname);
if (!bili && !douyu) return "";

// 斗鱼的游客页与关注较少的账号也会展示相同样式的推荐卡片。
if (douyu && document.querySelector(".FollowGuest-wrapper")) return "";

const platform = bili ? "bilibili" : "douyu";
const seen = {};
const rows = [];
let captured = 0;
let skipped = 0;

function nameText(v) {
    return typeof v === "string" ? v.replace(/\s+/g, " ").trim().slice(0, 80) : "";
}
function add(id, anchor, fromCapture) {
    id = String(id == null ? "" : id).trim();
    if (!id) return false;
    const key = platform + ":" + id;
    anchor = nameText(anchor);
    if (seen[key]) {
        const row = seen[key];
        if (!row.anchor && anchor) row.anchor = anchor;
        return false;
    }
    const row = {id: id, anchor: anchor};
    seen[key] = row;
    rows.push(row);
    if (fromCapture) captured++;
    return true;
}

// 1. 先收旁路脚本从关注接口累积的房间，DOM 扫描只作补全与兜底。
try {
    const cap = globalThis.__mygoFollowCapture;
    if (cap && cap.keys && cap.rows) {
        for (const key of cap.keys) {
            if (rows.length >= 1000) break;
            const cut = key.indexOf(":");
            if (cut < 0 || key.slice(0, cut) !== platform) continue;
            const row = cap.rows[key];
            if (row) add(row.id || key.slice(cut + 1), row.anchor || "", true);
        }
    }
} catch (e) {}

// 2. DOM 卡片扫描：只认关注列表容器的卡片，兼容旧版卡片结构。
let cards = [];
try {
    cards = document.querySelectorAll(bili
        ? ".my-favourite .favourite-cards .favourite-card"
        : ".DyCareLiveListCover, .DyCareLiveRecord");
} catch (e) {}
const cardTotal = cards ? cards.length : 0;
const excludedCards = [];
const excludedIDs = {};
for (const card of cards || []) {
    if (rows.length >= 1000) break;
    if (douyu && (card.closest(".Recommend-layoutContainer") ||
        !card.querySelector(".DyCareLiveListCover-groupEdit, .DyCareLiveRecord-groupEdit"))) {
        // 记录被排除的卡片及其直播间链接，步骤 3 的通用兜底不能再把它们捞回来。
        excludedCards.push(card);
        try {
            const links = card.matches && card.matches("a[href]") ? [card] : card.querySelectorAll("a[href]");
            for (const link of links || []) {
                const match = String(link.href || "").match(/^https?:\/\/(?:www\.)?douyu\.com\/([a-z0-9_]{1,40})\/?(?:[?#]|$)/i);
                if (match) excludedIDs[match[1]] = true;
            }
        } catch (e) {}
        skipped++;
        continue;
    }
    let id = "";
    // 卡片本身也可能是链接。头像或个人空间排在前面时继续查找直播间。
    const links = card.matches("a[href]") ? [card] : card.querySelectorAll("a[href]");
    for (const link of links) {
        const match = link.href.match(bili
            ? /^https?:\/\/live\.bilibili\.com\/([1-9]\d{0,15})\/?(?:[?#]|$)/i
            : /^https?:\/\/(?:www\.)?douyu\.com\/([a-z0-9_]{1,40})\/?(?:[?#]|$)/i);
        if (match) {
            id = match[1];
            break;
        }
    }
    // B 站卡片的头像和昵称链接指向个人空间。直播间号在卡片组件的 roomId 属性里。
    if (bili && !id) {
        const props = card.__vue__ && card.__vue__.$props;
        if (props && /^[1-9]\d{0,15}$/.test(String(props.roomId))) id = String(props.roomId);
    }
    if (!id) {
        skipped++;
        continue;
    }
    const name = bili ? card.querySelector(".anchor-name") :
        card.querySelector('.DyListCover-userName, [class*="anchorName"], [class*="anchor-name"]') ||
        card.querySelector(".DyListCover-user, .DyCover-user, .DyPlayCover-user");
    add(id, name ? name.textContent : "", false);
}

// 3. 通用兜底：页面上任意指向本站直播间的链接（改版或懒加载节点也能认出）。
try {
    const anchors = document.querySelectorAll("a[href]");
    for (const link of anchors || []) {
        if (rows.length >= 1000) break;
        const href = String(link.href || "");
        const match = href.match(bili
            ? /^https?:\/\/live\.bilibili\.com\/([1-9]\d{0,15})\/?(?:[?#]|$)/i
            : /^https?:\/\/(?:www\.)?douyu\.com\/([a-z0-9_]{1,40})\/?(?:[?#]|$)/i);
        if (!match || excludedIDs[match[1]]) continue;
        let excluded = false;
        try {
            for (const card of excludedCards) {
                if (card === link || (card.contains && card.contains(link))) { excluded = true; break; }
            }
            if (!excluded && link.closest && (link.closest(".Recommend-layoutContainer") ||
                link.closest("nav, header, footer, aside, .DyHeader, .DyFooter, .DySidebar"))) excluded = true;
        } catch (e) {}
        if (excluded) continue;
        let name = "";
        try {
            const label = link.querySelector(".anchor-name") ||
                (link.closest && link.closest(".favourite-card, [class*='DyCare']") || link);
            const owner = label && label.querySelector ? label.querySelector(".anchor-name, .DyListCover-userName, [class*='anchorName'], [class*='anchor-name']") : null;
            if (owner) name = owner.textContent || "";
            if (!name && label && label.textContent) name = label.textContent;
        } catch (e) {}
        add(match[1], name, false);
    }
} catch (e) {}

return JSON.stringify({
    platform: platform,
    rows: rows.slice(0, 1000),
    captured: captured,
    cards: cardTotal,
    skipped: skipped
});
