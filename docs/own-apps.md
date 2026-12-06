# Your own apps at pCloud, Google Drive and Dropbox

[← Back to the README](../README.md)

CryptBridge-v2 signs in to a cloud through rclone. Out of the box rclone uses **its own shared app**, which
every rclone user in the world shares. The services block or limit it from time to time, and Google is
retiring it. With **an app of your own** (free, at the service), the program no longer depends on it.

**Your vaults do not change:** same keys, same files, same check file. You only sign in once more.

| Service | Own app | Why |
|---|---|---|
| **Google Drive** | **required** | Google is retiring rclone's shared access during 2026 |
| **pCloud** | recommended | pCloud has blocked rclone's shared access for hours before (5 October 2026) |
| **Dropbox** | optional | keeps you independent of the limits the shared access has |
| **OneDrive** | not possible | personal Microsoft accounts can no longer register apps; rclone's access is used |
| **MEGA** | not needed | MEGA has no apps of this kind |

Every guide below is also in the program, with **Copy** buttons: *Menu > Cloud connections > New
connection*, or *Open* on a connection you have already.

> [!TIP]
> Already have an own app for the old [CryptBridge](https://github.com/burnersen/CryptBridge)? Use the same
> client ID and secret: the redirect addresses are the same.

## Where to enter it

- **New connection:** choose the kind of cloud, paste the **Client ID** and the **Client secret** into the
  card of the own app, then *Connect*. The browser opens the sign-in page of the service.
- **A connection you have already:** *Menu > Cloud connections > Open*, paste both codes, *Save app*, then
  confirm *Sign in again*. The new sign-in is made under a spare name and takes the place of the old one only
  once it works; the vaults in the connection are closed for a moment and open again by themselves. A
  running copy or move in one of them has to end first.
- *Use rclone's shared access again* (pCloud and Dropbox) forgets your app; the next sign-in uses the shared
  one again.

Client ID and secret are kept in the encrypted keyring, like the sign-in itself, and are used only for
signing in. The page never receives the secret back. An `rclone.conf` you import keeps the app its
connections already sign in with.

## Google Drive (required)

About 15 minutes, once, free. One app serves all your Google accounts.

1. Open the **[Google Cloud Console](https://console.cloud.google.com/projectcreate)** and sign in with your
   Google account. Create a new project, for example `CryptBridge`, and make sure it is selected at the top of
   the page.
2. Turn on the **[Google Drive API](https://console.cloud.google.com/apis/library/drive.googleapis.com)**:
   click **Enable**.
3. Open the **[Google Auth Platform](https://console.cloud.google.com/auth/overview)** and click **Get
   started**. App name `CryptBridge (personal)`, your own email address as support and contact address,
   audience **External**. Agree and click **Create**.
4. Open **[Data access](https://console.cloud.google.com/auth/scopes)**, click **Add or remove scopes** and add
   `https://www.googleapis.com/auth/drive` (tick it in the list, or paste it under *Manually add scopes*).
   Click **Update**, then **Save**.
5. Open **[Audience](https://console.cloud.google.com/auth/audience)**, add your own Google address under
   **Test users**, then click **Publish app** and confirm. If Google asks for a homepage and a privacy policy
   first, enter them under **Branding**, for example `https://github.com/burnersen/cryptbridge-v2`.

   > ⚠️ **Important:** while the app stays in *Testing*, Google ends every sign-in after 7 days. Publish it.
   > Done when *Publishing status* on the Audience page says **In production**. A sign-in made while the app
   > was in *Testing* still runs out: sign in again once after publishing.

   > 💡 **No verification needed.** Do not upload a logo and do not ask Google to check your branding. If
   > Google still reports that the homepage or the privacy policy is not right, ignore it. The app works
   > anyway; Google only shows the warning of step 8.

6. Open **[Clients](https://console.cloud.google.com/auth/clients)**, click **Create client**, choose the
   application type **Desktop app**, name it `CryptBridge` and click **Create**.
7. Copy the **Client ID** (it ends with `.apps.googleusercontent.com`) and the **Client secret** into the
   program.
8. Google then warns that it has not verified the app. That is expected: it is your own app, which only you
   use. Click **Advanced**, then **Go to CryptBridge (personal) (unsafe)** and **Continue**.

## pCloud (recommended)

> [!TIP]
> Request the app **now, while everything works**: pCloud has to approve it, which can take about a day.

1. Open **[My Apps on pCloud](https://docs.pcloud.com/my_apps/)**, log in with your pCloud account and request
   a new application.
2. Fill in the form like this and click **Create request**:

   | Field | Enter |
   |---|---|
   | App name | `CryptBridge (personal)` |
   | Application Type | **Personal use** |
   | Folder access | **All folders**, because your vaults are normal folders in your pCloud |
   | Write access | **Yes**, needed to upload files |
   | Website | `https://github.com/burnersen/cryptbridge-v2` |
   | Expected number of users | `1` |
   | Reason | the text below (also in the program, with a Copy button) |

   ```text
   Personal use only. I use the open-source tool CryptBridge-v2 (https://github.com/burnersen/cryptbridge-v2), which is based on rclone, to access my own pCloud account: it opens an encrypted folder of my pCloud on my own computers. Only my own pCloud account will use this app. It needs access to all folders because my existing encrypted folders are not inside an app folder, and write access to upload my files.
   ```

3. Once pCloud has approved the app, open it on My Apps, switch to **Settings** and enter
   `http://localhost:53682/` under **Redirect URIs**, exactly like this. Without it, the sign-in ends with
   *redirect_uri is not authorized*. Set *Allow implicit grant* to **Disallow** and click **Save changes**.
4. Copy the **Client ID** and the **Client secret** into the program.

## Dropbox (optional)

About five minutes, no approval needed.

1. Open the **[Dropbox App Console](https://www.dropbox.com/developers/apps)**, sign in and click **Create
   app**. Choose **Scoped access** and **Full Dropbox**, and give it a name of your own, for example
   "CryptBridge" followed by your name (Dropbox wants names that nobody else uses).
2. On the **Permissions** tab, tick `account_info.read`, `files.metadata.write`, `files.content.write`,
   `files.content.read` and `sharing.write`, then click **Submit**.
3. On the **Settings** tab, add `http://localhost:53682/` under **OAuth 2 Redirect URIs** and click **Add**.
4. Enter the **App key** as *Client ID* and the **App secret** as *Client secret*.

## When the sign-in fails

| The page of the service says | What to do |
|---|---|
| *redirect_uri is not authorized* / the redirect address is not allowed | Add the address the program shows (`http://localhost:53682/` for pCloud and Dropbox) to your app, exactly like this |
| *Invalid 'client_id'* (pCloud, without own app) | pCloud is blocking rclone's shared access at the moment: try again later, or set up your own app |
| *Google hasn't verified this app* | Expected: **Advanced**, **Go to … (unsafe)**, **Continue** |
| The client ID is invalid | Copy it again; a Google client ID ends with `.apps.googleusercontent.com` |

The browser sign-in waits up to 5 minutes. rclone answers it on `127.0.0.1:53682`, so only one sign-in can
run at a time.
