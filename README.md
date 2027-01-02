<h1 align="center">ChatCli</h1>

<p align="center"><b>Encrypted terminal chat for friends on the same Wi-Fi. Keep private chats running after you close the terminal.</b></p>
<p align="center"><code>Go 1.26+</code> · <code>Bubble Tea</code> · <code>libp2p Noise</code> · Windows / Linux</p>
<p align="center"><a href="#quick-start">Quick start</a> · <a href="#private-chat">Private chat</a> · <a href="#background-mode">Background mode</a> · <a href="#search-and-reply">Search and reply</a> · <a href="#group-rooms">Group rooms</a> · <a href="#photos-and-files">Photos and files</a> · <a href="#privacy-and-backups">Privacy</a></p>

## Quick start

**Windows and VS Code**

Put `chatcli.exe` in a trusted folder such as `%LOCALAPPDATA%\Programs\ChatCli`. Open **Edit environment variables for your account**, edit your user **Path**, and add that folder. Reopen your terminal. If you use VS Code, quit and restart the entire app. Run `where.exe chatcli` to check that the first match is the copy you installed.

**Linux**

Place the executable in a directory on your PATH, such as `~/.local/bin`. Give it execute permission and name it `chatcli`.

Run this command from any project directory.

```sh
chatcli
```

Use the arrow keys and Enter to choose a mode. Type `/` to browse commands, Tab to complete one, and Esc to go back. To send a message that starts with a slash, type two slashes, as in `//hello`.

**Try it on one computer.** Run `chatcli -foreground` in each of two terminals. Choose **Local test** in both, select the other window, compare fingerprints, and press **Y** on both sides. Test identities and messages disappear when you close the sessions.

## Private chat

1. On both computers, choose **Private chat** and set a local passphrase. Each person keeps their own passphrase.
2. Press **F2** and choose the Wi-Fi adapter connected to your trusted network. Select **Pair a new device** if prompted, then select each other.
3. Compare **Your fingerprint** on each screen with **Their fingerprint** on the other. Check both full fingerprints in person. Press **Y** only if both match. Press **N** if anything differs.
4. To reconnect automatically, run `/remember` on each device. After you unlock private chat, ChatCli checks the adapter, access point, and subnet. If the network changes or cannot be identified, select it manually. Use `/remember off` to revoke permission.

Open `/chats` and choose a saved contact even when they're offline. ChatCli saves outgoing messages locally and retries when both devices are online, unlocked, and able to connect. Neither person needs to keep the conversation open.

| Status | What it means |
| --- | --- |
| Pending | Your device saved the message. The recipient has not confirmed delivery. |
| Queued | The optional mailbox reported saving the encrypted message. The recipient has not yet confirmed it. |
| Delivered | The recipient's device confirmed that it saved the message. |
| Read | The recipient explicitly marked the message as read, for example with `/read 12` for message 12. |

Background delivery never marks a message as read. Older clients may not send receipts.

**Direct delivery is the default.** No account or server is required. If your computer shuts down while a message is pending, delivery waits until both devices reconnect. The optional [self-hosted encrypted mailbox](docs/mailbox.md) is off by default. ChatCli provides no hosted service. Only when both devices opt in and a message shows **Queued** can the recipient retrieve it while your computer is off, for up to seven days.

### Offline delivery across networks

Run `chatcli-mailbox` on a machine reachable by both devices over HTTPS. The [deployment guide](docs/mailbox.md) covers certificates, SPKI pins, device pairs and storage. The server needs its own TLS key and the two public device IDs from `/mailbox id`. Never give it a chat key or history passphrase.

1. Pair directly, verify fingerprints and open the private conversation on both devices.
2. On **both** devices enter `/mailbox on https://mail.example.org:8443 sha256/PIN`. Replace the origin and the entire pin with the administrator's verified values. The pin is optional and adds to normal certificate and hostname verification.
3. Check `/mailbox` on each device for **Mailbox enabled** before disconnecting. After that, the clients can be on different networks and online at different times. Wait for **Queued** before powering down the sender. Unlock the recipient within seven days while the relay is available.

Use `/mailbox off` on both devices to revoke consent. The relay can see authorized device relationships, timing and sizes. It cannot decrypt chat content. Group rooms and local test mode do not use the relay.

## Search and reply

Use these commands inside an unlocked private chat (including advanced and line modes) or a group room. They are unavailable in temporary local tests. Type `/help` for a reminder.

| Command | What it does |
| --- | --- |
| `/search train tickets` | Find a case-insensitive phrase in the current conversation, including quoted text. |
| `/search from:"Alice Chen" after:2026-05-01 before:2026-05-31 tickets` | Combine a sender, date range and keyword. |
| `/search scope:private from:me after:2026-05-01T09:00:00Z` | Search outgoing messages across paired contacts in the unlocked private archive. |
| `/search scope:rooms tickets` | From a room, search it and other saved room slots. |
| `/search scope:all tickets` | From a room, include both rooms and the unlocked private archive. Unlock private chat first and return home with `/home`. |
| `/reply 12 Let's take the early train` | Quote message #12 of the current conversation and send a reply. |

Room sender filters use the display name recorded in new signed messages. Names are self-reported. Search older labels as plain text or use the author's device ID. Older clients may show a sender tag in the message.

The default is `scope:current`. Supply a keyword, a sender or a date filter. Both ends of the range are inclusive. Dates use the entire local day. RFC3339 timestamps include a zone. Messages without a timestamp are excluded from date searches. Times come from device clocks.

Use `from:me`, a full case-sensitive device ID, `from:#abcdefgh` for its last eight characters, a nickname, a private alias or a displayed sender name. Quote names containing spaces. Room names attached to messages are self-reported labels. Use full fingerprints to verify identity.

Each page scans up to 256 messages per conversation, starting with the most recent local entries. Add `page:2` for the preceding block. Results show up to eight short excerpts ordered by message time. Narrow the filters if more match. Each extra room requires a masked passphrase prompt. Enter skips that room and Esc cancels the search. Other rooms open offline and close after each scan. Searching creates no plaintext index, sends no query to peers and never marks messages read. Results are visible on screen and may remain in terminal scrollback.

Use the **local number** shown by `/history` in the source conversation. Switch to that conversation before replying to a search hit. Each reply includes the local reference, the author's device nickname and up to 48 characters of context. Numbers can differ between devices. The quote is part of the sender's message and counts toward its byte limit. Older clients can display it as text. The quote represents what the sender wrote and cannot authenticate the original author. Rooms refuse quotes from before any current member joined.

## Background mode

Running `chatcli` starts the background process if needed and opens one interactive window. After closing the terminal, run `chatcli status` in another project. If it reports `running (private unlocked)`, private chat is still active. Run `chatcli` again and enter your passphrase to resume.

| Action | Effect |
| --- | --- |
| `chatcli start` | Start the background process without opening a window. A fresh session starts locked. |
| `chatcli status` | Check whether ChatCli is running and private chat is unlocked. |
| Close the terminal or VS Code, use `/quit`, or press Ctrl+C | Detach the interface. Unlocked private chats keep running. Group rooms and local tests close. |
| `/lock` in private chat or on the home screen | Disconnect private chats and close their database. Leave the background process running. |
| `chatcli stop` in a shell | Close the interface, wait for the database to close, and stop the background process. |

ChatCli installs no system service and does not start at boot. Sleep, shutdown, network loss, or system policies that terminate background processes can interrupt delivery.

Use `chatcli -foreground` for a standalone session. The legacy `-dir`, `-advanced`, `-line`, `-lan`, and nonzero `-port` options also run in the foreground. Avoid opening the same database in two processes.

### Private alerts

Use `/notify` at home or in a chat to see the current mode. Settings last for the running process, including across terminal reattachment. A new process starts with `/notify off`.

- `/notify bell` rings an attached terminal if it supports the bell.
- `/notify desktop` works even after detaching while private chat is unlocked. Linux needs a desktop session and a trusted system installation of `notify-send`. Windows uses the system notification sound.
- `/notify off` silences alerts.

New incoming texts, including newly synced room posts and mailbox messages, can trigger one alert every five seconds across all chats. Sent messages, duplicates, receipts and file offers stay silent. The Linux notice says only **ChatCli · New message**. Alerts reveal arrival timing to people nearby and may appear in OS notification history. Delivery is best effort and never marks messages read.

## Group rooms

At home or in an open room, use `/rooms` to list saved slot numbers and `/room N` to open a slot from 1 to 99. For example, use `/room 2` to set up a second room. Choose a separate local passphrase for each new slot. Each room supports up to **10 devices**, including yours.

- `/room` opens slot 1, including any existing single-room archive. Slot numbers are local. Friends can choose different numbers.
- An unused slot offers **Create a room** and **Join a room** after passphrase confirmation. Each slot has its own device keys and encrypted history. Verify fingerprints separately for each room.
- Switching slots locks the previous room and stops its network connections before the next unlock. `/leave` locks the room and returns home. It keeps the local archive and membership. Only the owner can remove a device from the signed member list using `/members` and the member number.

| Create or join | Find each other | Verify |
| --- | --- | --- |
| Choose **Create a room** and enter a name. | Select Wi-Fi and use `/invite` to choose the new member. | Compare both full fingerprints. |
| Choose **Join a room**. | Select Wi-Fi and choose the owner. | Both people press **Y** to approve or **N** to cancel. |

Use `/members` to see who's online. The owner can remove members. Authorized members can chat while the owner is offline. New members can sync messages sent after they joined. Catch-up requires an authorized device that still has the messages. Removal may take time to reach disconnected devices and cannot erase copies they already received.

Press **PgUp** or **PgDn** to browse history. Use `/tail -n 50` for recent messages, `/history 0` to hide earlier messages, or `/history --all` to browse everything in pages. These choices never delete records. Press Esc at the latest messages to lock the room. Reopen it with `/room N` and choose how much history to display.

## Photos and files

1. Type `/send` and paste or drag in an absolute path, or use `/send "C:\Pictures\Summer trip.jpg"`.
2. Check the filename and size, then enter `/confirm`. The invitation shares the filename and size, keeping the source path private.
3. The recipient chooses `/accept 1` or `/decline 1` using the invitation number shown. Use `/cancel` to cancel a transfer.
4. Browse saved items with `/files`. Preview a supported image with `/view 2`. **`/export 2` creates a plaintext copy** under `Exports`.

Files must be 1 byte to 8 MiB. Private chat can queue one attachment per contact. When both devices reconnect with queued files, answer the first invitation to let the other transfer proceed. Update both devices for this behavior. Room transfers go only to online members who accept. Resend interrupted room transfers manually. PNG, JPEG, and GIF files must decode successfully and fit within 8,192 pixels per side and 8 million pixels total. GIF previews show the first frame.

## Privacy and backups

- Use a long, unique passphrase of at least eight characters. **Lost passphrases cannot be recovered.** Private chats and rooms use separate identities and encrypted local archives.
- Wi-Fi discovery advertises your public device ID, color, and connection port. Your chosen name travels with messages. Names and colors can be copied. Verify identities by fingerprint.
- Set a display name with `/name Luna`. Use `/avatar` to choose a character and color. Characters stay local. Messages keep the color you chose when you sent them. The display name is stored in plaintext in `companion.name`.
- Protect the entire data directory, including device keys, settings, and any exported or older plaintext files. The default is `%APPDATA%\ChatCli` on Windows and `$XDG_CONFIG_HOME/ChatCli` or `~/.config/ChatCli` on Linux.
- Slot 1 keeps its original `room.db` and `data/` paths. Additional slots store their databases and shards under `rooms/N/`. Local slot numbers and file metadata are visible. Room names stay encrypted.
- Before upgrading or backing up, run `chatcli stop`, close standalone sessions, and copy the entire directory. Older versions cannot read an upgraded room index.

## Troubleshooting

If a friend doesn't appear, check that both devices use the same mode and network. Guest Wi-Fi, client isolation, or multicast restrictions can block discovery. Use `/advanced` and `/help` for manual connections. To revoke trust, check `/friends` and use `/forget` followed by the full peer ID.

For terminals with limited color support, try `chatcli -plain`. Use `chatcli -color always` to force color or `chatcli -still` to disable animation.

To build from source with Go 1.26 or later, run `go build -trimpath -buildvcs=false -o chatcli.exe .` in the repository root. On Linux, use `-o chatcli`.

## Building and extending ChatCli

The **Release** workflow builds the client and `chatcli-mailbox` with CGO disabled for Linux and Windows on amd64 and arm64. Manual runs upload a `chatcli` workflow artifact. Pushing a `v*` tag also publishes the eight binaries and `SHA256SUMS.txt` to GitHub Releases. Verify the downloads with `sha256sum -c SHA256SUMS.txt` in the directory containing all eight binaries. On Windows, compare `Get-FileHash .\chatcli-windows-amd64.exe -Algorithm SHA256` with its entry. On Linux, make the selected binary executable with `chmod +x`.

For trusted, compiled-in extensions, create one [extension.Registry](internal/extension/registry.go) per session and set `ui.Options.Extensions` in `main.go` before dispatch to foreground or background mode. Check registration errors at startup.

- `Register(extension.Command{Name, Usage, Run})` adds a local chat command. Names start with a slash and a lowercase ASCII letter. Built-ins and aliases are reserved. The handler receives a context and whitespace-separated arguments, and returns one printable line (up to 4096 bytes) or an error. Type `/` in chat to see usage.
- `OnMessage(func(context.Context, extension.Message) error)` observes accepted texts, including queued sends. Events carry local time, direction, scope and a peer or group ID. Keep IDs private. The API omits bodies, quotes and display names.
- Calls have a two-second deadline. Honor cancellation. Go cannot forcibly stop a handler that ignores its context. Each command allows one active call. Hooks run asynchronously with up to eight concurrent calls each, without ordering guarantees. Saturation drops events for that observer. `Failures()` counts dropped and failed hook calls without logging private details. Extensions run with the client's privileges.
