# App Store Connect Review Notes — Oasis (iOS)

Copy and paste the English section below into **App Store Connect → App Review Information → Notes**. Replace the placeholder server URL and credentials with a live **read-only (`viewer` role)** demo account created on your controller before submitting.

- **Public Privacy Policy URL**: `https://github.com/Avalonbtc/oasis/blob/main/docs/privacy-policy.md`
- **Create a viewer account on controller**:
  ```bash
  sudo -E -u oasis /opt/oasis/current/bin/oasis-server create-viewer -username reviewer -password 'CHANGE_ME'
  ```

---

```text
Oasis is a remote monitoring and alerting client for self-hosted Linux/GPU server fleets (similar to Hive OS / MinerStat / Grafana mobile companions).

1. Off-Device Monitoring Only (Guideline 3.1.5(iii) — Mining)
   - Oasis NEVER performs cryptocurrency mining, hashing, or background compute on the iOS device.
   - All telemetry comes from remote servers owned and operated by the user and reported through the user's self-hosted controller API.

2. "Wallets" Are Non-Custodial Pool Address Strings Only (Guideline 3.1.5(i)/(ii))
   - The Wallets screen stores public payout address templates (plain text strings) used to generate miner pool configurations on the user's remote servers.
   - The app does NOT generate private keys, does NOT hold/custody user funds, and does NOT support transfers, swaps, or purchasing digital currency.

3. Self-Hosted Accounts & Account Deletion (Guideline 5.1.1(v))
   - There is NO public sign-up or account creation inside the app.
   - Accounts are provisioned exclusively by the administrator of the user's own self-hosted controller server.
   - Users can sign out and remove all local credentials/server entries at any time via More -> Sign Out.

4. Demo Server & Read-Only Review Account
   - Controller URL: https://<YOUR_REVIEW_SERVER_URL>
   - Username: <YOUR_VIEWER_USERNAME>
   - Password: <YOUR_VIEWER_PASSWORD>
   - Role: viewer (read-only). Write/control actions (flight sheet apply, miner restart, overclocking, terminal, server test push) are intentionally disabled in the UI for viewer accounts and enforced server-side with HTTP 403.

5. Local Network Permission
   - Used solely to allow users to connect to self-hosted Oasis controllers on their LAN/VPN.

6. Push Notifications
   - Standard APNs push alerts notify operators of remote server offline, overheat, or fault events. No advertising or tracking SDKs are included.
```
