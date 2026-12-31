<h1 align="center">ChatCli</h1>

<p align="center"><b>Encrypted terminal chat for friends on the same Wi-Fi. Keep private chats running after you close the terminal.</b></p>
<p align="center"><code>Go 1.26+</code> · <code>Bubble Tea</code> · <code>libp2p Noise</code> · Windows / Linux</p>
<p align="center"><a href="#quick-start">Quick start</a> · <a href="#private-chat">Private chat</a> · <a href="#background-mode">Background mode</a> · <a href="#group-rooms">Group rooms</a> · <a href="#photos-and-files">Photos and files</a> · <a href="#privacy-and-backups">Privacy</a></p>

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
| Delivered | The recipient's device confirmed that it saved the message. |
| Read | The recipient explicitly marked the message as read, for example with `/read 12` for message 12. |

Background delivery never marks a message as read. Older clients may not send receipts.

**Direct delivery is the default.** No account or server is required. If your computer shuts down while a message is pending, delivery waits until both devices reconnect. The optional [experimental mailbox](docs/mailbox.md) is off by default. ChatCli provides no hosted service. Only when both devices opt in and a message shows **Queued** can the recipient retrieve it while your computer is off, for up to seven days.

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

## Group rooms

Open `/room` and set a separate local room passphrase. Each data directory supports one room with up to **10 devices**, including yours.

| Create or join | Find each other | Verify |
| --- | --- | --- |
| Choose **Create a room** and enter a name. | Select Wi-Fi and use `/invite` to choose the new member. | Compare both full fingerprints. |
| Choose **Join a room**. | Select Wi-Fi and choose the owner. | Both people press **Y** to approve or **N** to cancel. |

Use `/members` to see who's online. The owner can remove members. Authorized members can chat while the owner is offline. New members can sync messages sent after they joined. Catch-up requires an authorized device that still has the messages. Removal may take time to reach disconnected devices and cannot erase copies they already received.

Press **PgUp** or **PgDn** to browse history. Use `/tail -n 50` for recent messages, `/history 0` to hide earlier messages, or `/history --all` to browse everything in pages. These choices never delete records. Press Esc at the latest messages to lock the room. Reopen it with `/room` and choose how much history to display.

## Photos and files

1. Type `/send` and paste or drag in an absolute path, or use `/send "C:\Pictures\Summer trip.jpg"`.
2. Check the filename and size, then enter `/confirm`. The invitation shares the filename and size, keeping the source path private.
3. The recipient chooses `/accept 1` or `/decline 1` using the invitation number shown. Use `/cancel` to cancel a transfer.
4. Browse saved items with `/files`. Preview a supported image with `/view 2`. **`/export 2` creates a plaintext copy** under `Exports`.

Files must be 1 byte to 8 MiB. Private chat can queue one attachment per contact. Room transfers go only to online members who accept. Resend interrupted room transfers manually. PNG, JPEG, and GIF files must decode successfully and fit within 8,192 pixels per side and 8 million pixels total. GIF previews show the first frame.

## Privacy and backups

- Use a long, unique passphrase of at least eight characters. **Lost passphrases cannot be recovered.** Private chats and rooms use separate identities and encrypted local archives.
- Wi-Fi discovery advertises your public device ID, color, and connection port. Your chosen name travels with messages. Names and colors can be copied. Verify identities by fingerprint.
- Set a display name with `/name Luna`. Use `/avatar` to choose a character and color. Characters stay local. Messages keep the color you chose when you sent them. The display name is stored in plaintext in `companion.name`.
- Protect the entire data directory, including device keys, settings, and any exported or older plaintext files. The default is `%APPDATA%\ChatCli` on Windows and `$XDG_CONFIG_HOME/ChatCli` or `~/.config/ChatCli` on Linux.
- Before upgrading or backing up, run `chatcli stop`, close standalone sessions, and copy the entire directory. Older versions cannot read an upgraded room index.

## Troubleshooting

If a friend doesn't appear, check that both devices use the same mode and network. Guest Wi-Fi, client isolation, or multicast restrictions can block discovery. Use `/advanced` and `/help` for manual connections. To revoke trust, check `/friends` and use `/forget` followed by the full peer ID.

For terminals with limited color support, try `chatcli -plain`. Use `chatcli -color always` to force color or `chatcli -still` to disable animation.

To build from source with Go 1.26 or later, run `go build -trimpath -buildvcs=false -o chatcli.exe .` in the repository root. On Linux, use `-o chatcli`.
