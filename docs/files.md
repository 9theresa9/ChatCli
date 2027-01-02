# Attachments and code

## Queue a private file

1. Select a verified contact. Use `/send PATH` or `/paste`. Background sessions require absolute paths. The preview freezes a snapshot. Review the contact, name and size before using `/confirm`. Use Esc or `/cancel` to discard a preview.
2. `/queue` lists up to 16 confirmed files per contact, oldest first. By default each snapshot is 1 byte to 8 MiB. The encrypted queue survives restarts. Only the head can be offered or relayed.
3. A recipient must choose `/accept N` or `/decline N` using the invitation number. `/cancel` stops a transfer if there is no preview. To remove a specific queued file use `/cancel N` with the local archive number from `/queue`. Cancellation cannot retract a copy already sent to another device.

On compatible private direct links, a new invitation after an interruption still needs acceptance. The receiver can reuse one encrypted partial per contact for seven days from its last checkpoint. The offer ID, name, size and SHA-256 must match. The sender verifies the resumed offset and prefix hash against the frozen snapshot. The receiver verifies the whole file before archiving it. Older links, room transfers and relay downloads start at byte zero.

## Larger private files and batches

To send a document larger than 8 MiB, both participants must select the verified contact and set `/filelimit 32` or `/filelimit 64` before the transfer. `/filelimit` displays the saved limit in MiB. Set `/filelimit 8` to restore the default. Finish or cancel pending items before changing this setting. Pictures, room files, temporary sessions and helper relays keep the 8 MiB limit.

Use `/send PATH`, review the snapshot, then `/confirm`. The sender first queries the authenticated direct peer's capability without sending the file name, size or content. Older or lower-limit receivers leave the queue waiting. Upgrade both ends or adjust the receiving limit and reconnect. Use `/cancel N` to unblock later items. Avoid downgrading an archive containing large files or pending large transfers.

The receiver must explicitly accept. Large files use 12 KiB wire chunks over the encrypted session and independently authenticated 192 KiB blocks in the encrypted database. A restart reuses matching checkpoints after fresh consent and a prefix hash check. The receiver verifies SHA-256 before publishing the catalog entry. Single-peer progress shows average speed and estimated time for this attempt. `/export N` verifies the file again as it writes the plaintext copy.

A private database allows up to **256 MiB of logical large-file content** across all contacts, including encrypted previews and reserved incoming transfers. Allow extra physical space for encoding, database pages, ordinary attachments, exports and backups. Deleting large files releases the logical quota. Database pages may be reused without shrinking the file. Unconfirmed large previews are discarded on cancellation or next unlock. Interrupted receives expire after seven days, checked at unlock.

Use `/folder ABSOLUTE_DIRECTORY` in a private chat for a batch of up to 16 regular files totaling 8 MiB. The preview lists every file in name order. Links, dotfiles, subdirectories, empty files and invalid pictures reject the batch. `/confirm` queues all snapshots together if enough slots remain. Recipients still accept or decline each file separately.

For a local large-file check, `CHATCLI_TEST_LARGE=64 go test -count=1 -v -run '^TestLargeNegotiatedResumeAndExport$' ./internal/transfer` exercises the 64 MiB limit with an interrupted transfer and records sampled Go heap usage during resumed delivery. It needs temporary disk space on both test endpoints. This sample excludes mapped database pages and is not a process memory limit.

## Room catch-up

A room preview uses `/confirm` for the currently online peers in the preview. Use **`/confirm all`** to queue an encrypted snapshot for the entire current signed roster, including offline members. A membership change before confirmation requires a new preview. There are up to 16 queued room snapshots. Use `/queue` for pending counts and `/cancel N` to withdraw an outstanding offer by its archive number.

The sender and each recipient must eventually be online in the same room together. No member forwards another member's file. Catch-up matches both device IDs and admission versions. New and readmitted members cannot receive earlier queued files. Removal takes effect when the sender learns the new signed roster. Every recipient decides independently. On a disconnect before completion the file restarts from byte zero with fresh consent. A saved acceptance or decline can replay the final receipt after a lost acknowledgement. A refusal closes that recipient’s attempt. Busy peers can retry on a later exchange. Upgrade both peers for busy retries and receipt replay.

## Terminal shortcut

Run `chatcli send FULL_DEVICE_ID PATH` or `chatcli send LOCAL_ALIAS PATH`. Use a unique local alias. The command unlocks the existing private store in a terminal, shows the full recipient ID and snapshot details, then requires `/confirm`. It queues locally and exits. Unlock ChatCli on Wi-Fi for delivery. If the store is already open, use `/send` inside that session. Shell history and process listings may retain command arguments.

### Local files and deletion

`/files [N] [type:file|picture] [date:YYYY-MM-DD] [peer:ID]` filters the current conversation. Combine filters to narrow results. Use the local calendar date and exact device ID. For sent room files the stored peer label is `room`. Pages contain up to eight matches and scan at most 250 entries. Repeat your filters with the earlier page number.

Local expiry is off by default. `/fileexpiry 30 confirm` removes local catalog entries at least 30 calendar days old, skipping pending transfers. Accepts 1–3650 days. Cleanup runs when enabled, on reopening the encrypted conversation, and once per local day on browsing or preparing files. Use `/fileexpiry` to inspect or `/fileexpiry off` to disable. Existing deletions cannot be undone.

`/files` lists archive numbers. `/view N` previews a picture. `/export N` writes a plaintext copy. Finish or cancel previews and pending transfers before using `/deletefile N confirm` or `/deletefile all confirm` in this conversation. Deletion removes local archive references and preserves numbering. The all option also discards interrupted receive progress. Shared encrypted storage blocks, exports, backups and other devices' copies can remain. File archives are local and separate from linked-device message deletion.

## Clipboard and code

- `/paste` reads an image only on request and shows a small text preview. ChatCli validates dimensions, re-encodes PNG pixels and requires `/confirm` before sharing. Up to 8 million pixels, 8192 per side and 8 MiB of PNG data are supported.
- `/code go fmt.Println("hello")` sends inline code immediately. `/codefile go ABSOLUTE_PATH` previews a frozen text snapshot. In the same conversation use `/codeconfirm` to send the whole file or `/codecancel` to discard it. Small terminals may show only part of a preview. Check for secrets first.
- Code travels as ordinary printable signed chat text with a language label and quoted literal. Printable UTF-8, tabs and line breaks are supported. CRLF becomes LF. The limit is 128 lines and 4096 encoded bytes including the label and escapes. Use `/send` for larger files. Syntax coloring is local and approximate. ChatCli never executes code.
- `/copy N` copies a message or decoded code to the **plaintext system clipboard**. Other applications, clipboard managers and OS sync may retain it. Review untrusted code before pasting into a terminal.

Linux needs local Wayland with `wl-paste` / `wl-copy`, or local X11 with `xclip`, installed in a trusted system location. Windows uses the system clipboard for PNG or uncompressed 24/32-bit DIB images and the system `clip.exe` for text. Desktop operations time out after two seconds. No shell, temporary screenshot file or clipboard contents in command arguments are needed.
