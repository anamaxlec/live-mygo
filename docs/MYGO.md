# MyGo 技术参考

项目锁定 `github.com/egoist/mygo v1.0.0-beta.19`。本目录的 [mygo/](mygo/README.md) 保留提交 `b02f13981d96` 的历史文档快照与 [MIT 许可证](mygo/MYGO-LICENSE)。核对当前 API 和行为时使用 [v1.0.0-beta.19 源码与文档](https://github.com/egoist/mygo/tree/v1.0.0-beta.19)。

[v1.0.0-beta.19 发布说明](https://github.com/egoist/mygo/releases/tag/v1.0.0-beta.19) · [在线文档](https://mygo.egoist.dev/)

桌面 UI 已迁移到 [1.0 的保留模式和信号 API](https://github.com/egoist/mygo/blob/v1.0.0-beta.19/docs/ui/migration.md)。窗口通过 `mountView` 跟踪尺寸、主题和页面更新，输入、弹窗和封面加载使用局部信号。旧版文档中的 `ui.Context` 参数和样式链不再适用。

以下历史文档可用于定位 Windows 适配的概念。具体接口以锁定版本为准。

- [窗口](mygo/windows.md)和[原生 UI 窗口](mygo/ui/windows.md)：标题栏安全区、透明背景、窗口控制、全屏与系统材质。
- [布局](mygo/ui/layout.md)和[输入](mygo/ui/input.md)：控件尺寸、焦点、键盘快捷键；`ui.Cmd` 在 Windows 上对应 Ctrl。
- [原生界面](mygo/native.md)与 [UI 文档目录](mygo/ui/README.md)：绘制、动画、列表与弹出面板。
- [系统凭据](mygo/native.md#secrets)：账号加密密钥通过 MyGo 保存在系统存储，Windows 使用 Credential Manager。

获取与项目一致的框架源码：

```sh
go mod download
go list -m -f '{{.Dir}}' github.com/egoist/mygo
```

原生视频和 MyGo UI 的合成关系需要查看该模块的 `internal/windows/surface.go`、`compositor.go`、`webview_embed.go` 和 `titlebar.go`。Live MyGo 的对应实现是 `internal/player/surface_windows.go`、`library_windows.go` 与 `internal/app/ui_player.go`。
