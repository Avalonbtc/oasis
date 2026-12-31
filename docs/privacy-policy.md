# Oasis（绿洲）隐私政策 / Privacy Policy

**生效日期 / Effective Date:** 2026-12-31

---

## 中文版

Oasis（绿洲，以下简称“本应用”）是一款用于连接用户**自托管主控服务器**的远程集群监控与告警客户端。我们高度重视你的隐私与数据安全，特此说明本应用如何处理信息：

### 1. 我们收集的信息
- **设备推送令牌（APNs / FCM Push Token）**：仅在你授权系统通知后生成，用于向你的设备投递矿机离线、高温与故障告警。该令牌**不与身份信息绑定、不用于广告、不用于跨应用追踪**。
- **用户主动填写的主控地址与会话令牌**：仅加密保存于设备系统钥匙串（iOS Keychain / Android Keystore）中，仅用于连接你主动配置的主控服务器，不会上传至任何第三方分析或广告平台。

### 2. 我们不收集的信息
- 本应用**不**包含广告 SDK、第三方行为分析 SDK 或跨应用追踪器。
- 本应用**不**收集地理位置、通讯录、相册、麦克风或健康数据。
- 本应用**不**生成或存储加密货币私钥，也不托管任何数字资产。

### 3. 本地计算与网络声明
- 本应用**绝不在手机本地执行任何算力计算或挖矿任务**；所有硬件监控与运维操作均在用户自有的远程 Linux 服务器上执行。
- 局域网权限（iOS `NSLocalNetworkUsageDescription`）仅用于访问你在局域网内部署的自托管 Oasis 主控服务。

### 4. 数据保留与删除
- 你可以随时在 App 内「更多 → 退出登录」清除本机保存的会话凭据，或在「更多 → 已登录设备会话」中撤销对应设备的令牌与会话。
- 卸载本应用将自动清除本机本地存储的所有数据。

### 5. 联系方式
如有隐私相关问题，请通过项目 GitHub 仓库 Issues 联系维护者：<https://github.com/Avalonbtc/oasis/issues>

---

## English

Oasis is a remote monitoring and alerting client for **self-hosted fleet controller servers**. We respect your privacy and minimize data handling strictly to app functionality:

### 1. Data We Process
- **Push Notification Token (APNs / FCM)**: Generated only after you grant notification permission, solely to deliver offline, overheat, and fault alerts for your servers. Not linked to your identity, not used for advertising, and never used for cross-app tracking.
- **Controller URL & Session Tokens**: Stored encrypted on-device in the OS Keychain / Keystore and sent exclusively to the self-hosted server you configure.

### 2. Data We Do Not Collect
- No advertising SDKs, no third-party analytics trackers, and no cross-app tracking.
- No location, contacts, photos, microphone, or health data.
- No cryptocurrency private keys or custodial wallet data.

### 3. Off-Device Processing & Local Network Access
- Oasis **never performs cryptocurrency mining or heavy compute on your iOS/Android device**. It is strictly a remote monitoring console for user-owned servers.
- Local network permission is used solely to reach a self-hosted Oasis controller running on your LAN or VPN.

### 4. Retention & Deletion
- You can sign out at any time (`More → Sign Out`) to clear local credentials, or revoke sessions from `More → Signed-in Devices`.
- Uninstalling the app deletes all locally stored configuration data.

### 5. Contact
For privacy inquiries, please open an issue at <https://github.com/Avalonbtc/oasis/issues>.
