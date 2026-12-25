// 只读取当前关注页已渲染的卡片。返回字段不包含个人主页 UID、Cookie 或页面存储。
const bili = location.origin === "https://link.bilibili.com" &&
    /^\/p\/center\/index\/?$/.test(location.pathname) &&
    /^#\/user-center\/follow(?:[/?]|$)/.test(location.hash);
const douyu = location.origin === "https://www.douyu.com" &&
    /^\/directory\/myFollow\/?$/.test(location.pathname);
if (!bili && !douyu) return "";

// 斗鱼的游客页与关注较少的账号也会展示相同样式的推荐卡片。
if (douyu && document.querySelector(".FollowGuest-wrapper")) return "";

const cards = document.querySelectorAll(bili
    ? ".my-favourite .favourite-cards .favourite-card"
    : ".DyCareLiveListCover, .DyCareLiveRecord");
const rows = [];
for (const card of cards) {
    if (douyu && (card.closest(".Recommend-layoutContainer") ||
        !card.querySelector(".DyCareLiveListCover-groupEdit, .DyCareLiveRecord-groupEdit"))) continue;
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
    if (!id) continue;
    const name = bili ? card.querySelector(".anchor-name") :
        card.querySelector('.DyListCover-userName, [class*="anchorName"], [class*="anchor-name"]') ||
        card.querySelector(".DyListCover-user, .DyCover-user, .DyPlayCover-user");
    rows.push({id, anchor: name ? name.textContent.trim().slice(0, 80) : ""});
    if (rows.length >= 1000) break;
}
return JSON.stringify({platform: bili ? "bilibili" : "douyu", rows});
