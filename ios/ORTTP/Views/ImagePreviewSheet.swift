import SwiftUI
import UIKit

private final class PhotoSaveHelper: NSObject {
    var onComplete: ((Error?) -> Void)?

    @objc func image(_ image: UIImage, didFinishSavingWithError error: Error?, contextInfo: UnsafeRawPointer?) {
        onComplete?(error)
    }
}

struct ImagePreviewSheet: View {
    @EnvironmentObject private var client: RelayClient
    @Environment(\.dismiss) private var dismiss

    let item: ClipItem
    @State private var fullImage: UIImage?
    @State private var scale: CGFloat = 1.0
    @State private var saveHelper = PhotoSaveHelper()

    var body: some View {
        NavigationStack {
            ZStack {
                Color.black.ignoresSafeArea()
                if let img = fullImage {
                    Image(uiImage: img)
                        .resizable()
                        .scaledToFit()
                        .scaleEffect(scale)
                        .gesture(
                            MagnificationGesture()
                                .onChanged { val in
                                    scale = max(1.0, min(val, 4.0))
                                }
                                .onEnded { _ in
                                    if scale < 1.05 {
                                        withAnimation(.spring()) { scale = 1.0 }
                                    }
                                }
                        )
                        .onTapGesture(count: 2) {
                            withAnimation(.spring()) {
                                scale = scale > 1.2 ? 1.0 : 2.2
                            }
                        }
                } else {
                    ProgressView()
                        .tint(.white)
                }
            }
            .toolbar {
                ToolbarItem(placement: .navigationBarLeading) {
                    Button("关闭") { dismiss() }
                        .foregroundColor(.white)
                }
                ToolbarItemGroup(placement: .navigationBarTrailing) {
                    Button {
                        Task { await client.copyItem(item) }
                    } label: {
                        Label("复制", systemImage: "doc.on.doc")
                    }
                    .foregroundColor(.white)

                    Button {
                        saveToPhotos()
                    } label: {
                        Label("保存", systemImage: "square.and.arrow.down")
                    }
                    .foregroundColor(.white)
                    .disabled(fullImage == nil)
                }
            }
            .toolbarBackground(.black.opacity(0.6), for: .navigationBar)
            .toolbarBackground(.visible, for: .navigationBar)
        }
        .task {
            if let path = item.imageUrl {
                fullImage = await client.loadImage(path: path)
            }
        }
    }

    private func saveToPhotos() {
        guard let img = fullImage else { return }
        saveHelper.onComplete = { err in
            Task { @MainActor in
                if let err = err {
                    client.showToast("保存失败: \(err.localizedDescription)")
                } else {
                    client.hapticSuccess()
                    client.showToast("已保存到相册")
                }
            }
        }
        UIImageWriteToSavedPhotosAlbum(
            img,
            saveHelper,
            #selector(PhotoSaveHelper.image(_:didFinishSavingWithError:contextInfo:)),
            nil
        )
    }
}
