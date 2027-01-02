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

## Conversation dashboard

- Press **F4** at home or enter `/inbox` for a keyboard picker combining saved private chats and room slots. Use the arrows and Enter. Locked rooms show only their slot until unlocked in this terminal.
- Use `/lang zh` or `/lang en` for Chinese or English navigation. Use `/settings save` to remember the language with notification and idle-lock preferences. Protocol commands and some technical messages stay in English.
- In the interactive editor, ordinary unsent text is saved in the conversation’s encrypted database on refresh or exit. **F6** parks a draft so you can enter commands and restores it when the prompt is empty. Ctrl+U clears the current input. Home `/drafts` lists drafts in unlocked conversations. Slash commands, file paths in the transfer picker and passwords are excluded. Drafts stay on this device. A sudden shutdown may lose the last keystrokes.

## Private chat

1. On both computers, choose **Private chat** and set a local passphrase. Each person keeps their own passphrase.
2. Press **F2** and choose the Wi-Fi adapter connected to your trusted network. Select **Pair a new device** if prompted, then select each other.
3. Compare **Your fingerprint** on each screen with **Their fingerprint** on the other. Check both full fingerprints in person. Press **Y** only if both match. Press **N** if anything differs.
4. To reconnect automatically, run `/remember` on each device. After you unlock private chat, ChatCli checks the adapter, access point, and subnet. If the network changes or cannot be identified, select it manually. Use `/remember off` to revoke permission.

Open `/chats` and choose a saved contact even when they're offline. ChatCli saves outgoing messages locally and retries when both devices are online, unlocked, and able to connect. Neither person needs to keep the conversation open.

| Status | What it means |
| --- | --- |
| Pending | Your device saved the message. The recipient has not confirmed delivery. |
| Queued | Your authorized Wi-Fi helper reported saving the sealed message. The recipient has not yet confirmed it. |
| Delivered | The recipient's device confirmed that it saved the message. |
| Read | The receiving client reported displaying the message or its user chose `/read 12`. |

The interactive transcript marks fully displayed incoming rows read. Hidden or partial rows, search results, previews, detached sessions and line mode do not automatically send read receipts. A terminal reporting loss of focus pauses this behavior. Terminals without focus reporting cannot tell whether you are looking at the screen. Use `/read N` for explicit acknowledgement. Use `/readers N` on a sent message to see its status or the room members who have or have not acknowledged reading it.

### Offline delivery on Wi-Fi

**Chat delivery uses the local network only.** Select the trusted Wi-Fi adapter on the same IPv4 subnet. A subnet check cannot identify the underlying medium, so avoid VPNs and virtual adapters. No remote mailbox, account or server process is required. Without a helper, an encrypted local queue waits until both computers are online again.

For different online hours, pair and verify A, B and a third ChatCli computer H with each other. Each uses `/relay id` to display its full ID. H authorizes the pair with `/relay allow ID_A ID_B`. A and B each open their direct conversation and type `/relay via ID_H`. Wait until both report **Relay enabled** with `/relay`. Only subsequent messages qualify.

A can power down after **Queued**. B can collect from H later within seven days. H must be unlocked and reachable separately by each party. H sees relationships, sizes and timing, and can drop data. Only the endpoints can read sealed messages. Use `/relay off` to stop or `/relay deny ID_A ID_B` on H to revoke and clear the pair. See [limits and trust model](docs/mailbox.md).

For two helpers, verify and authorize both separately. Both endpoints use `/relay via ID_H ID_K` while directly connected. A single acknowledged copy permits delivery, and the second can catch up later. Check each helper with `/relay` and inspect its per-direction quotas on the helper with `/relay usage ID_A ID_B`. The helpers learn timing and pair relationships. Cleanup of redundant copies after delivery is best effort.

### Managing conversations

- `/pin on|off`, `/mute on|off`, `/unread` and `/diag` manage the selected chat. In rooms, `/mention N text` uses the member number from `/members` and bypasses mute if notifications are on. Room unread counts start with new arrivals.
- `/edit N text` and `/recall N` change your own post. Actions travel as authenticated messages. Recalls hide the post on updated clients once received. They cannot erase prior copies, quotes, backups or screen output. Upgrade all participants, as earlier versions may display raw actions. Local numbers stay stable and can have gaps.
- `/react N 👍` sets your reaction, `/react N -` removes it. `/thread N text` adds a reply and `/thread N` shows recent replies. `/star N`, `/unstar N` and `/stars [end]` manage local favorites. Thread and favorite views cover 100 local records at a time.
- **Deletion** removes a message with `/delete N confirm` or all text in this conversation with `/delete all confirm`. Repeat per conversation. Deletion clears local pending items and syncs to your linked computers. Recipients retain their own copies. In-flight deliveries may finish. Stable IDs remain for replay protection and encrypted blocks can remain on disk. `/burn 60` schedules deletion of newly read incoming messages after 60 seconds, including on next unlock if closed. Use `/burn 0` to stop scheduling new expirations.
- **Own computers only**. Verify each pair directly. On both sides use `/device id`, then `/device link OTHER_FULL_ID confirm`. This authorizes access to **all private text history** and deletion. Each device keeps independent keys. `/mirror [end]` shows 20 synchronized private copies, and `/mirror N delete confirm` queues removal back to the source, which propagates it to its other linked devices. Use `/timeline [page]` to merge 20 local positions with a window of 20 linked copies, filtered to the selected peer and currently linked sources. Each page is sorted by device time. The view shows pending deletion confirmations and never marks messages read. Each pair needs direct contact. Files and device keys are excluded. In a room, admit each computer separately, then repeat with the room-specific IDs to synchronize deletions. Membership still gates history. `/device unlink ID` stops future sync and keeps existing copies.

For verified private chats, use `/schedule 30m TEXT` (also local HH:MM or RFC3339) or `/remind N 30m`. Append `list` or `cancel ID` to either command to manage that chat’s tasks. Up to 64 local tasks can be scheduled within a year. Overdue tasks run at next unlock. Deleting history leaves scheduled sends intact. Use `/forward N FULL_PEER_ID` to preview text, then repeat with `confirm` within a minute.

In a room or private chat, `/jump N` and `/lastread` show a message. `/clear` lists deletion options. Preview a range with `/select 10-20` or a local date with `/select on:2027-01-02` (recent 100). Use `/select cancel` or `/select delete confirm` within a minute. Deletion syncs to linked devices.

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

Each page scans up to 256 messages per conversation, starting with the most recent local entries. Add `page:2` for the preceding block. Results show up to eight short excerpts ordered by message time. Use `/search next` to continue within that window and then move on to older windows. Each extra room requires a masked passphrase prompt. Enter skips that room and Esc cancels the search. Other rooms open offline and close after each scan. Searching creates no plaintext index, sends no query to peers and never marks messages read. Results are visible on screen and may remain in terminal scrollback.

Use the **local number** shown by `/history` in the source conversation. Switch to that conversation before replying to a search hit. Each reply includes the local reference, the author's device nickname and up to 48 characters of context. Numbers can differ between devices. The quote is part of the sender's message and counts toward its byte limit. Older clients can display it as text. The quote represents what the sender wrote and cannot authenticate the original author. Rooms refuse quotes from before any current member joined.

## Background mode

Running `chatcli` starts the background process if needed and opens one interactive window. After closing the terminal, run `chatcli status` in another project. If it reports `running (private unlocked)`, private chat is still active. Run `chatcli` again and enter your passphrase to resume.

| Action | Effect |
| --- | --- |
| `chatcli start` | Start the background process without opening a window. A fresh session starts locked. |
| `chatcli status` | Check whether ChatCli is running and private chat is unlocked. |
| Close the terminal or VS Code, use `/quit`, or press Ctrl+C | Detach the interface. Unlocked private chats keep running. Rooms with `/background on` stay online. Other rooms and local tests close. |
| `/lock` in private chat or on the home screen | Lock private chats and background rooms. Leave the background process running. |
| `chatcli stop` in a shell | Close the interface, wait for the database to close, and stop the background process. |

ChatCli installs no system service and does not start at boot by default. See [optional locked startup and recovery](docs/startup.md). Sleep, shutdown, network loss, or system policies that terminate background processes can interrupt delivery.

Use `chatcli -foreground` for a standalone session. The legacy `-dir`, `-advanced`, `-line`, `-lan`, and nonzero `-port` options also run in the foreground. Avoid opening the same database in two processes.

### Private alerts

Use `/notify` at home or in a chat to see the current mode. Settings last for the running process, including across terminal reattachment. A new process starts with `/notify off` unless you explicitly save preferences. Use `/settings` to inspect options, `/settings save` to remember notifications and auto-lock, and `/settings reset` to restore defaults on next launch.

- `/notify bell` rings an attached terminal if it supports the bell.
- `/notify desktop` works even after detaching while private chat is unlocked. Linux needs a desktop session and a trusted system installation of `notify-send`. Windows uses the system notification sound.
- `/notify off` silences alerts.

New incoming texts, including newly synced room posts and relayed messages, can trigger one alert every five seconds across all chats. Sent messages, duplicates, receipts and file offers stay silent. The Linux notice says only **ChatCli · New message**. Alerts reveal arrival timing to people nearby and may appear in OS notification history. Delivery is best effort and never marks messages read.

## Group rooms

At home or in an open room, use `/rooms` to list saved slot numbers and `/room N` to open a slot from 1 to 99. For example, use `/room 2` to set up a second room. Choose a separate local passphrase for each new slot. Each room supports up to **10 devices**, including yours.

- `/room` opens slot 1, including any existing single-room archive. Slot numbers are local. Friends can choose different numbers.
- An unused slot offers **Create a room** and **Join a room** after passphrase confirmation. Each slot has its own device keys and encrypted history. Verify fingerprints separately for each room.
- Switching slots locks the previous room by default. In desktop mode, use `/background on` in an online room to keep it syncing after `/home`, a switch or detach. Use `/background off` to restore the default. A new terminal needs the room passphrase again. `/leave` locks the room and returns home. It keeps the local archive and membership. Only the owner can remove a device from the signed member list using `/members` and the member number.

| Create or join | Find each other | Verify |
| --- | --- | --- |
| Choose **Create a room** and enter a name. | Select Wi-Fi and use `/invite` to choose the new member. | Compare both full fingerprints. |
| Choose **Join a room**. | Select Wi-Fi and choose the owner. | Both people press **Y** to approve or **N** to cancel. |

Use `/members` to see who's online. The owner can remove members. Authorized members can chat while the owner is offline. New members can sync messages sent after they joined. Catch-up requires an authorized device that still has the messages. Removal may take time to reach disconnected devices and cannot erase copies they already received.

Press **PgUp** or **PgDn** to browse history. Use `/tail -n 50` for recent messages, `/history 0` to hide earlier messages, or `/history --all` to browse everything in pages. These choices never delete records. Use `/leave` to lock the room. Reopen it with `/room N` and choose how much history to display.

Use `/notice`, `/pinmsg`, `/joins`, `/alias`, `/poll`, `/vote` and `/results` in rooms. Votes are public. The owner can grant content moderation with `/admin MEMBER on` and revoke it with `off`. Only the owner changes membership. See [room permissions](docs/rooms.md) for delegation, @all and membership changes.

## Photos and files

1. Type `/send` and paste or drag in an absolute path, or use `/send "C:\Pictures\Summer trip.jpg"`.
2. Check the filename and size, then enter `/confirm`. The invitation shares the filename and size, keeping the source path private.
3. The recipient chooses `/accept 1` or `/decline 1` using the invitation number shown. Use `/cancel` to cancel a transfer.
4. Browse saved items with `/files`. Preview a supported image with `/view 2`. **`/export 2` creates a plaintext copy** under `Exports`.

By default, files must be 1 byte to 8 MiB. Private chat can queue 16 files per contact and resume interrupted direct transfers after fresh acceptance. Room `/confirm` targets online members. `/confirm all` queues for the current signed roster. Each recipient must reconnect directly to the sender and accept. Use `/queue`, `/cancel N`, `/deletefile N confirm` or `/deletefile all confirm`. File deletion affects this computer only. PNG, JPEG, and GIF files must decode successfully and fit within 8,192 pixels per side and 8 million pixels total. GIF previews show the first frame.

Use `/paste` to preview a clipboard image or `chatcli send ID_OR_ALIAS PATH` in a terminal to queue a file with confirmation while the store is closed. Share code with `/code LANG text` or `/codefile LANG ABSOLUTE_PATH`, then `/codeconfirm` or `/codecancel` for files. Inline code, emphasis and strikethrough markers get local coloring. `/copy N` puts plaintext on the system clipboard. See [attachments and code](docs/files.md).

For larger private documents, both peers must opt in with `/filelimit 32` or `/filelimit 64` (MiB). Pictures, rooms, batches and relays stay at 8 MiB. Preview a private batch with `/folder ABSOLUTE_DIRECTORY`. Filter `/files` by type, date or peer. Optional `/fileexpiry 30 confirm` deletes eligible local files. See [limits and encrypted resume](docs/files.md).

## Code collaboration

Use `/bundle LANG ABS_PATH | ABS_PATH` to preview up to four files, then `/codeconfirm` or `/codecancel`. Use `/codeview N [first_line]`, `/comment N LINE text` and `/snippets` for numbered code, thread comments and starred snippets. See [code display and safety](docs/code.md).

## Optional AI assistant

AI is off by default. Type `/ai` inside a private chat or room to check the configured destination and confirmation commands. No account or AI service is needed for messaging. `/bot stats` counts session events locally.

Set `CHATCLI_AI_PROVIDER` and `CHATCLI_AI_MODEL` before starting ChatCli. For example, choose `deepseek` with `DEEPSEEK_API_KEY` or `openai` with `OPENAI_API_KEY`. Use `/ai config use PROVIDER MODEL` to save a choice inside the unlocked vault. Credentials stay in the environment. Restart an existing background process after changing settings.

Preview locally with `/ai preview summary last:10`, `/ai ask #4-8 What changed?`, `/ai reply #7`, or `/ai polish TEXT`. Other tasks include todos, unread, meeting, translate, explain, review and find. Review the target and masked text with `/ai page N`, then use the displayed confirmation within two minutes or `/ai cancel`. Masking can miss private details. Legacy `/ai summary confirm deepseek` and similar shortcuts skip preview.

**Confirmation can share up to 20 messages (8 KiB) in plaintext with the selected provider.** Cloud requests leave your Wi-Fi and may incur charges. Only the offline Linux llama.cpp runner accepts the original `/ai summary confirm`. See [provider setup and privacy](docs/assistant.md) for Ollama, Qwen, compatible HTTPS services, CLI adapters and cancellation.

## Privacy and backups

Use `chatcli usage` for logical storage totals. Offline `chatcli compact [room N]` on Linux verifies the rewritten encrypted database and retains a separate rollback copy. Read the [backup and recovery drill](docs/recovery.md) first.

Use `/autolock 15` for a 15-minute idle lock in this process, including detached time. It defaults to off. Use `/diag` in a chat to check delivery backlog and network state without printing message text. Stop ChatCli before `chatcli check [room N]`, `chatcli passwd [room N]`, `chatcli backup FILE` or `chatcli -dir NEW_DIRECTORY restore FILE`. Private signing keys move into the encrypted store upon unlock. Keep copies of old data protected and never run a restored identity alongside the original. See [backup, restore and key storage](docs/security.md).

- Use a long, unique passphrase of at least eight characters. **Lost passphrases cannot be recovered.** Private chats and rooms use separate identities and encrypted local archives.
- Wi-Fi discovery advertises your public device ID, color, and connection port. Your chosen name travels with messages. Names and colors can be copied. Verify identities by fingerprint.
- Set a display name with `/name Luna`. Use `/avatar` to choose a character and color. Characters stay local. Messages keep the color you chose when you sent them. A name set before private setup stays in `companion.name` until first private unlock. After migration, unlock private chat before renaming or using the private name in rooms.
- Protect the entire data directory, including device keys, settings, and any exported or older plaintext files. The default is `%APPDATA%\ChatCli` on Windows and `$XDG_CONFIG_HOME/ChatCli` or `~/.config/ChatCli` on Linux.
- Slot 1 keeps its original `room.db` and `data/` paths. Additional slots store their databases and shards under `rooms/N/`. Local slot numbers and file metadata are visible. Room names stay encrypted.
- Before upgrading or backing up, run `chatcli stop`, close standalone sessions, and copy the entire directory. Older versions cannot read an upgraded room index.

## Troubleshooting

If a friend doesn't appear, check that both devices use the same mode and network. Guest Wi-Fi, client isolation, or multicast restrictions can block discovery. Use `/advanced` and `/help` for manual connections. To revoke trust, check `/friends` and use `/forget` followed by the full peer ID.

For terminals with limited color support, try `chatcli -plain`. Use `chatcli -color always` to force color or `chatcli -still` to disable animation.

To build from source with Go 1.26 or later, run `go build -trimpath -buildvcs=false -o chatcli.exe .` in the repository root. On Linux, use `-o chatcli`.

## Building and extending ChatCli

Use `chatcli update-check` to explicitly query GitHub for a stable version. It never auto-installs updates. See [release verification](docs/updates.md) for checking the signed provenance of tagged builds.

The **Release** workflow builds the client with CGO disabled for Linux and Windows on amd64 and arm64. Manual runs upload a `chatcli` workflow artifact. Pushing a `v*` tag also publishes the four binaries and `SHA256SUMS.txt` to GitHub Releases. Only canonical `vMAJOR.MINOR.PATCH` tags are stable releases. Other `v*` tags produce prereleases. Verify the downloads with `sha256sum -c SHA256SUMS.txt` in the directory containing all four binaries. On Windows, compare `Get-FileHash .\chatcli-windows-amd64.exe -Algorithm SHA256` with its entry. On Linux, make the selected binary executable with `chmod +x`.

For trusted, compiled-in extensions, create one [extension.Registry](internal/extension/registry.go) per session and set `ui.Options.Extensions` in `main.go` before dispatch to foreground or background mode. Check registration errors at startup.

- `Register(extension.Command{Name, Usage, Run})` adds a local chat command. Names start with a slash and a lowercase ASCII letter. Built-ins and aliases are reserved. The handler receives a context and whitespace-separated arguments, and returns one printable line (up to 4096 bytes) or an error. Type `/` in chat to see usage.
- `OnMessage(func(context.Context, extension.Message) error)` observes accepted texts, including queued sends. Events carry local time, direction, scope and a peer or group ID. Keep IDs private. The API omits bodies, quotes and display names.
- Calls have a two-second deadline. Honor cancellation. Go cannot forcibly stop a handler that ignores its context. Each command allows one active call. Hooks run asynchronously with up to eight concurrent calls each, without ordering guarantees. Saturation drops events for that observer. `Failures()` counts dropped and failed hook calls without logging private details. Extensions run with the client's privileges.
