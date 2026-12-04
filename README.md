# ORTTP — N1 局域网图文极速互传

基于 **N1 盒子 (`192.168.1.75:8765`)** 中转的 **Windows + iOS** 局域网图文剪贴板工具。

## 特性
- **N1 盒子中转服务端 (`server/`)**：Go 单二进制（`linux/arm64`），支持 WebSocket 实时推送、自动生成图片缩略图、滚动保留最近 100 条（超限自动清理旧图）、可选口令鉴权，自带内置 Web 兜底页。
- **Windows 客户端 (`windows/`)**：Tauri v2 原生桌面端，托盘常驻、全局快捷键 `Alt + Shift + V` 秒呼出/隐藏、支持【粘贴并发送】、直接 `Ctrl+V`、拖拽图片、一键复制文字/原图位图到剪贴板，以及「收到自动复制」开关。
- **iOS 客户端 (`ios/`)**：SwiftUI 原生客户端（iOS 16+），使用系统原生 `PasteButton` 实现**零弹窗一键粘贴发送**，支持相册原图发送、全屏预览、一键复制文字/图片与保存相册。

---

## 1. N1 盒子部署

将 `dist/n1/` 目录下的文件上传到 N1 盒子后执行：

```bash
chmod +x install-n1.sh
./install-n1.sh ./orttp-server-linux-arm64
```

服务默认监听 `0.0.0.0:8765`，数据保存在 `/opt/orttp/data`。如需设置访问口令，可编辑 `/opt/orttp/orttp.env` 填写 `ORTTP_TOKEN=你的口令`，然后 `sudo systemctl restart orttp.service`。

---

## 2. Windows 客户端

直接运行 `dist/windows/ORTTP.exe`（需系统已内置 Edge WebView2）。
- `Alt + Shift + V`：全局呼出/隐藏窗口
- 关闭窗口自动缩入系统托盘，右键托盘可快速【发送当前剪贴板】或【退出】

---

## 3. iOS 全能签订阅源

在全能签（ESign）-> **软件源** -> **添加** 中粘贴以下订阅地址：

```text
https://raw.githubusercontent.com/0xSny/ORTTP/main/esign-source.json
```

添加后在源内即可直接下载最新版 **ORTTP** 并使用你的自签证书签名安装。
