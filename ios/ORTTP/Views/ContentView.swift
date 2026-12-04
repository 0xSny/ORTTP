import PhotosUI
import SwiftUI
import UIKit
import UniformTypeIdentifiers

struct ContentView: View {
    @EnvironmentObject private var client: RelayClient
    @Environment(\.openURL) private var openURL

    @State private var inputText: String = ""
    @State private var selectedPhotos: [PhotosPickerItem] = []
    @State private var showSettings: Bool = false
    @State private var previewItem: ClipItem?
    @State private var copiedItemID: String?

    var body: some View {
        NavigationStack {
            VStack(spacing: 0) {
                if client.items.isEmpty {
                    emptyView
                } else {
                    timelineList
                }
                bottomComposer
            }
            .background(Color(.systemGroupedBackground))
            .navigationTitle("ORTTP")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .navigationBarLeading) {
                    HStack(spacing: 6) {
                        Circle()
                            .fill(client.isConnected ? Color.green : Color.orange)
                            .frame(width: 9, height: 9)
                        Text(client.isConnected ? "已连 N1" : "重连中")
                            .font(.caption.weight(.medium))
                            .foregroundColor(.secondary)
                    }
                    .onTapGesture {
                        client.reconnect()
                    }
                }
                ToolbarItemGroup(placement: .navigationBarTrailing) {
                    if let latest = client.items.first {
                        Button {
                            Task {
                                await client.copyItem(latest)
                                markCopied(latest.id)
                            }
                        } label: {
                            Label("复制最新", systemImage: "doc.on.clipboard")
                                .font(.subheadline.weight(.semibold))
                        }
                    }
                    Button {
                        showSettings = true
                    } label: {
                        Image(systemName: "gearshape")
                    }
                }
            }
            .overlay(alignment: .top) {
                if let msg = client.toastMessage {
                    ToastView(message: msg)
                        .transition(.move(edge: .top).combined(with: .opacity))
                }
            }
            .sheet(isPresented: $showSettings) {
                SettingsView()
                    .environmentObject(client)
            }
            .sheet(item: $previewItem) { item in
                ImagePreviewSheet(item: item)
                    .environmentObject(client)
            }
            .onChange(of: selectedPhotos) { newItems in
                guard !newItems.isEmpty else { return }
                let picked = newItems
                selectedPhotos = []
                Task {
                    for photo in picked {
                        if let data = try? await photo.loadTransferable(type: Data.self) {
                            let ext = photo.supportedContentTypes.first?.preferredFilenameExtension ?? "jpg"
                            let mime = photo.supportedContentTypes.first?.preferredMIMEType ?? "image/jpeg"
                            await client.sendImage(data: data, fileName: "photo.\(ext)", mimeType: mime)
                        }
                    }
                }
            }
        }
    }

    private var emptyView: some View {
        ScrollView {
            VStack(spacing: 12) {
                Spacer(minLength: 80)
                Image(systemName: "arrow.left.arrow.right.circle.fill")
                    .font(.system(size: 52))
                    .foregroundStyle(.blue.gradient)
                Text("暂无中转记录")
                    .font(.headline)
                Text("点击底部「粘贴」按钮可直接免弹窗发送剪贴板里的截图或文字")
                    .font(.subheadline)
                    .foregroundColor(.secondary)
                    .multilineTextAlignment(.center)
                    .padding(.horizontal, 36)
            }
            .frame(maxWidth: .infinity)
        }
        .refreshable {
            await client.refresh()
        }
    }

    private var timelineList: some View {
        List {
            ForEach(client.items) { item in
                ClipCardView(
                    item: item,
                    isCopied: copiedItemID == item.id,
                    onCopy: {
                        Task {
                            await client.copyItem(item)
                            markCopied(item.id)
                        }
                    },
                    onOpenPreview: {
                        previewItem = item
                    },
                    onOpenURL: { url in
                        openURL(url)
                    }
                )
                .listRowInsets(EdgeInsets(top: 6, leading: 14, bottom: 6, trailing: 14))
                .listRowSeparator(.hidden)
                .listRowBackground(Color.clear)
                .swipeActions(edge: .trailing, allowsFullSwipe: true) {
                    Button(role: .destructive) {
                        Task { await client.deleteItem(item) }
                    } label: {
                        Label("删除", systemImage: "trash")
                    }
                }
            }
        }
        .listStyle(.plain)
        .refreshable {
            await client.refresh()
        }
    }

    private var bottomComposer: some View {
        VStack(spacing: 8) {
            Divider()
            HStack(spacing: 8) {
                PasteButton(payloadType: PastedClipPayload.self) { payloads in
                    client.handlePastedPayloads(payloads)
                }
                .labelStyle(.titleAndIcon)
                .buttonBorderShape(.capsule)
                .tint(.blue)

                PhotosPicker(selection: $selectedPhotos, maxSelectionCount: 5, matching: .images) {
                    Label("相册", systemImage: "photo.on.rectangle")
                        .font(.subheadline.weight(.semibold))
                        .padding(.horizontal, 12)
                        .padding(.vertical, 7)
                        .background(Color(.secondarySystemFill))
                        .clipShape(Capsule())
                }

                Spacer()

                if client.isSending {
                    ProgressView()
                        .scaleEffect(0.85)
                }
            }

            HStack(alignment: .bottom, spacing: 8) {
                TextField("输入文字发往电脑...", text: $inputText, axis: .vertical)
                    .lineLimit(1...4)
                    .padding(.horizontal, 12)
                    .padding(.vertical, 8)
                    .background(Color(.secondarySystemBackground))
                    .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))

                Button {
                    let textToSend = inputText
                    inputText = ""
                    Task { await client.sendText(textToSend) }
                } label: {
                    Image(systemName: "arrow.up.circle.fill")
                        .font(.system(size: 32))
                        .foregroundColor(inputText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? .gray : .blue)
                }
                .disabled(inputText.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty)
            }
        }
        .padding(.horizontal, 14)
        .padding(.bottom, 10)
        .background(.ultraThinMaterial)
    }

    private func markCopied(_ id: String) {
        copiedItemID = id
        Task {
            try? await Task.sleep(nanoseconds: 1_500_000_000)
            if copiedItemID == id {
                copiedItemID = nil
            }
        }
    }
}

private struct ClipCardView: View {
    @EnvironmentObject private var client: RelayClient

    let item: ClipItem
    let isCopied: Bool
    let onCopy: () -> Void
    let onOpenPreview: () -> Void
    let onOpenURL: (URL) -> Void

    @State private var thumbImage: UIImage?

    var body: some View {
        VStack(alignment: .leading, spacing: 10) {
            HStack {
                Text(item.sender)
                    .font(.caption.weight(.bold))
                    .foregroundColor(.blue)
                    .padding(.horizontal, 8)
                    .padding(.vertical, 3)
                    .background(Color.blue.opacity(0.12))
                    .clipShape(Capsule())

                Text(item.formattedTime)
                    .font(.caption)
                    .foregroundColor(.secondary)

                Spacer()

                if let ttl = item.remainingTTLText {
                    Text(ttl)
                        .font(.caption2)
                        .foregroundColor(.orange)
                }

                if item.isImage, let w = item.width, let h = item.height, w > 0, h > 0 {
                    Text("\(w)×\(h) · \(item.formattedSize)")
                        .font(.caption2)
                        .foregroundColor(.secondary)
                }
            }

            if item.isImage {
                Group {
                    if let img = thumbImage {
                        Image(uiImage: img)
                            .resizable()
                            .scaledToFit()
                            .frame(maxWidth: .infinity, maxHeight: 240, alignment: .leading)
                            .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
                            .onTapGesture(perform: onOpenPreview)
                    } else {
                        RoundedRectangle(cornerRadius: 10, style: .continuous)
                            .fill(Color(.secondarySystemFill))
                            .frame(height: 150)
                            .overlay(ProgressView())
                    }
                }
                .task(id: item.id) {
                    if let path = item.thumbUrl ?? item.imageUrl {
                        thumbImage = await client.loadImage(path: path)
                    }
                }
            } else {
                Text(item.text ?? "")
                    .font(.body)
                    .textSelection(.enabled)
                    .frame(maxWidth: .infinity, alignment: .leading)
            }

            HStack(spacing: 10) {
                Button(action: onCopy) {
                    Label(isCopied ? "已复制" : (item.isImage ? "复制图片" : "复制文字"),
                          systemImage: isCopied ? "checkmark" : "doc.on.doc")
                        .font(.subheadline.weight(.semibold))
                        .frame(maxWidth: .infinity)
                        .padding(.vertical, 8)
                        .background(isCopied ? Color.green.opacity(0.15) : Color.blue.opacity(0.12))
                        .foregroundColor(isCopied ? .green : .blue)
                        .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
                }
                .buttonStyle(.plain)

                if !item.isImage, let url = item.firstURL {
                    Button {
                        onOpenURL(url)
                    } label: {
                        Label("打开链接", systemImage: "safari")
                            .font(.subheadline.weight(.semibold))
                            .padding(.horizontal, 12)
                            .padding(.vertical, 8)
                            .background(Color(.secondarySystemFill))
                            .foregroundColor(.primary)
                            .clipShape(RoundedRectangle(cornerRadius: 10, style: .continuous))
                    }
                    .buttonStyle(.plain)
                }
            }
        }
        .padding(12)
        .background(Color(.secondarySystemGroupedBackground))
        .clipShape(RoundedRectangle(cornerRadius: 14, style: .continuous))
    }
}
