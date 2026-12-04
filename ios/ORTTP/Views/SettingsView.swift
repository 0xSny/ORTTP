import SwiftUI

struct SettingsView: View {
    @EnvironmentObject private var client: RelayClient
    @Environment(\.dismiss) private var dismiss

    @State private var draftURL: String = ""
    @State private var draftToken: String = ""
    @State private var draftDeviceName: String = ""
    @State private var testStatus: String = ""
    @State private var isTesting: Bool = false
    @State private var confirmClear: Bool = false

    var body: some View {
        NavigationStack {
            Form {
                Section("N1 中转服务器") {
                    LabeledContent("地址") {
                        TextField("http://192.168.1.75:8765", text: $draftURL)
                            .keyboardType(.URL)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                            .multilineTextAlignment(.trailing)
                    }
                    LabeledContent("口令") {
                        SecureField("未设口令可留空", text: $draftToken)
                            .textInputAutocapitalization(.never)
                            .autocorrectionDisabled()
                            .multilineTextAlignment(.trailing)
                    }
                    LabeledContent("设备名") {
                        TextField("iPhone", text: $draftDeviceName)
                            .multilineTextAlignment(.trailing)
                    }

                    Button {
                        runTest()
                    } label: {
                        HStack {
                            Text(isTesting ? "测试中..." : "测试连接")
                            Spacer()
                            if !testStatus.isEmpty {
                                Text(testStatus)
                                    .font(.caption)
                                    .foregroundColor(.secondary)
                            }
                        }
                    }
                    .disabled(isTesting)
                }

                Section("数据管理") {
                    Button("清空 N1 盒子全部历史记录", role: .destructive) {
                        confirmClear = true
                    }
                }

                Section {
                    Text("默认使用局域网直连 192.168.1.75:8765。若在外网通过 Tailscale / 内网穿透访问，只需将地址修改为对应 IP 或域名即可。")
                        .font(.footnote)
                        .foregroundColor(.secondary)
                }
            }
            .navigationTitle("设置")
            .navigationBarTitleDisplayMode(.inline)
            .toolbar {
                ToolbarItem(placement: .cancellationAction) {
                    Button("取消") { dismiss() }
                }
                ToolbarItem(placement: .confirmationAction) {
                    Button("保存") {
                        client.serverURL = draftURL
                        client.token = draftToken.trimmingCharacters(in: .whitespacesAndNewlines)
                        client.deviceName = draftDeviceName.trimmingCharacters(in: .whitespacesAndNewlines).isEmpty ? "iPhone" : draftDeviceName.trimmingCharacters(in: .whitespacesAndNewlines)
                        client.reconnect()
                        dismiss()
                    }
                }
            }
            .alert("确认清空所有记录？", isPresented: $confirmClear) {
                Button("取消", role: .cancel) {}
                Button("清空", role: .destructive) {
                    Task {
                        await client.clearAll()
                        dismiss()
                    }
                }
            } message: {
                Text("将同步删除 N1 盒子上保存的所有文字与图片缓存。")
            }
            .onAppear {
                draftURL = client.serverURL
                draftToken = client.token
                draftDeviceName = client.deviceName
            }
        }
    }

    private func runTest() {
        isTesting = true
        testStatus = ""
        Task {
            let res = await client.checkHealth(urlOverride: draftURL, tokenOverride: draftToken)
            isTesting = false
            switch res {
            case .success(let (health, ms)):
                testStatus = "成功 \(ms)ms · v\(health.version) · \(health.itemCount)条"
            case .failure(let err):
                testStatus = "失败: \(err.localizedDescription)"
            }
        }
    }
}
