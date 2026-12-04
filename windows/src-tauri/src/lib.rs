use arboard::{Clipboard, ImageData};
use image::ImageFormat;
use reqwest::multipart;
use std::borrow::Cow;
use std::io::Cursor;
use std::path::PathBuf;
use std::sync::Mutex;
use tauri::menu::{Menu, MenuItem};
use tauri::tray::{MouseButton, MouseButtonState, TrayIconBuilder, TrayIconEvent};
use tauri::{AppHandle, Manager, State, Window, WindowEvent};
use tauri_plugin_global_shortcut::{GlobalShortcutExt, ShortcutState};

struct TrayConfig {
    server_url: String,
    token: Option<String>,
    sender: String,
}

struct AppState {
    tray_cfg: Mutex<TrayConfig>,
    http: reqwest::Client,
}

impl Default for AppState {
    fn default() -> Self {
        Self {
            tray_cfg: Mutex::new(TrayConfig {
                server_url: "http://192.168.1.75:8765".to_string(),
                token: None,
                sender: "Windows".to_string(),
            }),
            http: reqwest::Client::new(),
        }
    }
}

fn toggle_main_window(app: &AppHandle) {
    if let Some(win) = app.get_webview_window("main") {
        let visible = win.is_visible().unwrap_or(false);
        let minimized = win.is_minimized().unwrap_or(false);
        if visible && !minimized {
            let _ = win.hide();
        } else {
            let _ = win.unminimize();
            let _ = win.show();
            let _ = win.set_focus();
        }
    }
}

fn show_main_window(app: &AppHandle) {
    if let Some(win) = app.get_webview_window("main") {
        let _ = win.unminimize();
        let _ = win.show();
        let _ = win.set_focus();
    }
}

#[tauri::command]
fn sync_tray_config(
    state: State<'_, AppState>,
    server_url: String,
    token: Option<String>,
    sender: String,
) {
    if let Ok(mut cfg) = state.tray_cfg.lock() {
        cfg.server_url = server_url;
        cfg.token = token;
        cfg.sender = sender;
    }
}

#[tauri::command]
fn hide_main_window(window: Window) -> Result<(), String> {
    window.hide().map_err(|e| e.to_string())
}

#[tauri::command]
fn set_always_on_top(window: Window, on_top: bool) -> Result<(), String> {
    window.set_always_on_top(on_top).map_err(|e| e.to_string())
}

#[tauri::command]
fn clipboard_write_text(text: String) -> Result<(), String> {
    let mut cb = Clipboard::new().map_err(|e| e.to_string())?;
    cb.set_text(text).map_err(|e| e.to_string())
}

async fn fetch_bytes(
    client: &reqwest::Client,
    url: &str,
    token: Option<&str>,
) -> Result<Vec<u8>, String> {
    let mut req = client.get(url);
    if let Some(t) = token {
        if !t.is_empty() {
            req = req.header("X-Token", t);
        }
    }
    let resp = req.send().await.map_err(|e| e.to_string())?;
    if !resp.status().is_success() {
        return Err(format!("HTTP {}", resp.status()));
    }
    let bytes = resp.bytes().await.map_err(|e| e.to_string())?;
    Ok(bytes.to_vec())
}

#[tauri::command]
async fn clipboard_write_image_url(
    state: State<'_, AppState>,
    url: String,
    token: Option<String>,
) -> Result<(), String> {
    let bytes = fetch_bytes(&state.http, &url, token.as_deref()).await?;
    let dyn_img = image::load_from_memory(&bytes).map_err(|e| format!("解码图片失败: {e}"))?;
    let rgba = dyn_img.to_rgba8();
    let (w, h) = rgba.dimensions();
    let img_data = ImageData {
        width: w as usize,
        height: h as usize,
        bytes: Cow::Owned(rgba.into_raw()),
    };
    let mut cb = Clipboard::new().map_err(|e| e.to_string())?;
    cb.set_image(img_data).map_err(|e| e.to_string())
}

#[tauri::command]
async fn save_image_url(
    state: State<'_, AppState>,
    url: String,
    token: Option<String>,
    file_name: String,
) -> Result<String, String> {
    let bytes = fetch_bytes(&state.http, &url, token.as_deref()).await?;
    let dl_dir = dirs::download_dir().ok_or_else(|| "无法定位下载目录".to_string())?;
    let safe_name = std::path::Path::new(&file_name)
        .file_name()
        .and_then(|n| n.to_str())
        .unwrap_or("orttp_image.png");
    let mut target: PathBuf = dl_dir.join(safe_name);
    if target.exists() {
        let stem = target
            .file_stem()
            .and_then(|s| s.to_str())
            .unwrap_or("orttp_image")
            .to_string();
        let ext = target
            .extension()
            .and_then(|s| s.to_str())
            .unwrap_or("png")
            .to_string();
        for i in 1..1000 {
            let candidate = dl_dir.join(format!("{stem}_{i}.{ext}"));
            if !candidate.exists() {
                target = candidate;
                break;
            }
        }
    }
    std::fs::write(&target, bytes).map_err(|e| e.to_string())?;
    Ok(target.to_string_lossy().to_string())
}

async fn send_clipboard_impl(
    http: &reqwest::Client,
    server_url: &str,
    token: Option<&str>,
    sender: &str,
) -> Result<serde_json::Value, String> {
    let base = server_url.trim_end_matches('/');
    enum ClipPayload {
        Image(Vec<u8>),
        Text(String),
    }

    let payload = {
        let mut cb = Clipboard::new().map_err(|e| format!("读取剪贴板失败: {e}"))?;
        if let Ok(img) = cb.get_image() {
            let rgba = image::RgbaImage::from_raw(
                img.width as u32,
                img.height as u32,
                img.bytes.into_owned(),
            )
            .ok_or_else(|| "剪贴板图像格式无效".to_string())?;
            let mut png_bytes = Vec::new();
            image::DynamicImage::ImageRgba8(rgba)
                .write_to(&mut Cursor::new(&mut png_bytes), ImageFormat::Png)
                .map_err(|e| format!("编码 PNG 失败: {e}"))?;
            ClipPayload::Image(png_bytes)
        } else if let Ok(txt) = cb.get_text() {
            if txt.trim().is_empty() {
                return Err("剪贴板为空".to_string());
            }
            ClipPayload::Text(txt)
        } else {
            return Err("剪贴板中没有可发送的文字或图片".to_string());
        }
    };

    match payload {
        ClipPayload::Image(png_bytes) => {
            let part = multipart::Part::bytes(png_bytes)
                .file_name("clipboard.png")
                .mime_str("image/png")
                .map_err(|e| e.to_string())?;
            let form = multipart::Form::new()
                .text("sender", sender.to_string())
                .part("file", part);
            let mut req = http.post(format!("{base}/api/image")).multipart(form);
            if let Some(t) = token {
                if !t.is_empty() {
                    req = req.header("X-Token", t);
                }
            }
            let resp = req.send().await.map_err(|e| format!("发送失败: {e}"))?;
            if !resp.status().is_success() {
                return Err(format!("服务端返回 HTTP {}", resp.status()));
            }
            resp.json::<serde_json::Value>()
                .await
                .map_err(|e| e.to_string())
        }
        ClipPayload::Text(txt) => {
            let mut req = http
                .post(format!("{base}/api/text"))
                .json(&serde_json::json!({
                    "text": txt,
                    "sender": sender,
                }));
            if let Some(t) = token {
                if !t.is_empty() {
                    req = req.header("X-Token", t);
                }
            }
            let resp = req.send().await.map_err(|e| format!("发送失败: {e}"))?;
            if !resp.status().is_success() {
                return Err(format!("服务端返回 HTTP {}", resp.status()));
            }
            resp.json::<serde_json::Value>()
                .await
                .map_err(|e| e.to_string())
        }
    }
}

#[tauri::command]
async fn send_clipboard_now(
    state: State<'_, AppState>,
    server_url: String,
    token: Option<String>,
    sender: String,
) -> Result<serde_json::Value, String> {
    send_clipboard_impl(&state.http, &server_url, token.as_deref(), &sender).await
}

#[cfg_attr(mobile, tauri::mobile_entry_point)]
pub fn run() {
    tauri::Builder::default()
        .manage(AppState::default())
        .plugin(tauri_plugin_global_shortcut::Builder::new().build())
        .invoke_handler(tauri::generate_handler![
            sync_tray_config,
            hide_main_window,
            set_always_on_top,
            clipboard_write_text,
            clipboard_write_image_url,
            save_image_url,
            send_clipboard_now,
        ])
        .setup(|app| {
            // 注册全局快捷键 Alt+Shift+V（冲突时不崩溃）
            if let Err(err) =
                app.global_shortcut()
                    .on_shortcut("Alt+Shift+V", |app, _shortcut, event| {
                        if event.state == ShortcutState::Pressed {
                            toggle_main_window(app);
                        }
                    })
            {
                eprintln!("register shortcut Alt+Shift+V failed: {err}");
            }

            // 创建系统托盘
            let open_item = MenuItem::with_id(app, "open", "打开 ORTTP", true, None::<&str>)?;
            let send_item =
                MenuItem::with_id(app, "send_clip", "发送当前剪贴板", true, None::<&str>)?;
            let quit_item = MenuItem::with_id(app, "quit", "退出", true, None::<&str>)?;
            let menu = Menu::with_items(app, &[&open_item, &send_item, &quit_item])?;

            let mut tray_builder = TrayIconBuilder::new()
                .menu(&menu)
                .tooltip("ORTTP 剪贴中转 (Alt+Shift+V)");
            if let Some(icon) = app.default_window_icon() {
                tray_builder = tray_builder.icon(icon.clone());
            }
            tray_builder
                .on_tray_icon_event(|tray, event| {
                    if let TrayIconEvent::Click {
                        button: MouseButton::Left,
                        button_state: MouseButtonState::Up,
                        ..
                    } = event
                    {
                        toggle_main_window(tray.app_handle());
                    }
                })
                .on_menu_event(|app, event| match event.id.as_ref() {
                    "open" => show_main_window(app),
                    "send_clip" => {
                        let handle = app.clone();
                        tauri::async_runtime::spawn(async move {
                            let state = handle.state::<AppState>();
                            let (url, token, sender) = {
                                let cfg = state.tray_cfg.lock().unwrap();
                                (cfg.server_url.clone(), cfg.token.clone(), cfg.sender.clone())
                            };
                            let _ = send_clipboard_impl(
                                &state.http,
                                &url,
                                token.as_deref(),
                                &sender,
                            )
                            .await;
                        });
                    }
                    "quit" => app.exit(0),
                    _ => {}
                })
                .build(app)?;

            Ok(())
        })
        .on_window_event(|window, event| {
            if let WindowEvent::CloseRequested { api, .. } = event {
                api.prevent_close();
                let _ = window.hide();
            }
        })
        .run(tauri::generate_context!())
        .expect("error while running tauri application");
}
