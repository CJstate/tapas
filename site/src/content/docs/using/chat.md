---
title: Chat with pi
description: Home is a chat with pi, the coding agent. Ask it to build or explain something, watch the reply stream in, and stop it any time.
sidebar:
  order: 1
---

Home is a chat with pi, the same coding agent as the pi coding agent app, with the same model. Type what you want built or explained and press Enter. Shift+Enter starts a new line.

- The first message opens the conversation at its own address (`/chat/<id>`), so reloading the page or going back keeps it.
- The reply streams in: pi's text, its reasoning (folded, open it to read), and each tool call it makes as a row you can open to see what it sent and what came back.
- While a reply streams the box is locked, and its button stops pi. Stop ends the reply where it is.
- **New chat** in the header goes back to an empty Home. The header also shows the open conversation's title, the start of its first message.
- **Conversations** in the header lists your past conversations, the most recent first. Pick one to reopen it where you left off.
- Reloading the page while a reply streams, or losing the connection, does not lose the reply: pi goes on, and the chat shows what pi wrote so far and follows the rest.
- **Open in terminal**, beside the box once pi has replied, continues the open conversation in a pi terminal app, with its history. See [Continue in a terminal](#continue-in-a-terminal).
- **Build with Pi**, beside the empty box, takes what you typed and starts a pi coding agent app instead, so you can watch pi work in a terminal. It is also in New app and the search palette.

Everything Home used to show is on the **Apps** page: what needs your attention, the running count, storage notices, your apps and **Try a sample**. The Apps item in the sidebar counts what needs you. Jobs are on the **Jobs** page.

## Your chat app

Chat runs in an app of your own, **pi chat**, which Home creates. Opening Home starts nothing. Your first message creates the app, or starts it when it is stopped, shows its start steps, and sends the message once it runs. That takes a minute the first time.

The chat app shows in Apps like any other app, with no **Open**: it has no page of its own, and its address refuses everyone. It is never shared, and you have one: creating a second is refused, since chat would not know which to use. To start over, delete it in Apps: your conversations stay, in your home folder, and a new chat app finds them.

It stops when unused like your other apps. A reply that is streaming counts as use, however long it takes and whether or not a page shows it, so the app never stops in the middle of one. When it has stopped, the next message starts it again and is sent once it runs, and **Conversations** offers to start it. Each conversation is a pi session in `~/.pi/agent/chat-sessions`, apart from the terminal's, and pi works in the starter project's folder. Pi runs its tool calls without asking, as it does in the terminal.

## Continue in a terminal

Some work needs the full terminal: a long build, a shell, pi's own commands. Once pi has replied, **Open in terminal** beside the box starts a pi terminal app on the open conversation and opens its page. The app is named after the conversation and works in the chat's folder. pi there opens the same conversation, history and all, every time the app starts.

One pi writes a conversation at a time, so whoever has that app running has the conversation:

- While the terminal app is starting, running or stopping, the chat shows the conversation but takes no message. A note says where it continues, with a link to the app, and what pi does there shows up in the chat as it saves it. **Open terminal** beside the box opens the app.
- **Resume here** stops the terminal app, after asking: work pi is doing there ends. Once the app has stopped, the chat has the conversation again, with everything the terminal added, and you can send messages.
- **Open in terminal** on that conversation later, or starting its terminal app from Apps, hands it to the terminal again. A conversation has one terminal app. Starting it is refused while a chat reply streams.

Quitting pi in the terminal leaves a shell, and the app still has the conversation. Stop the app, or use **Resume here**, to chat in it again.

## When something goes wrong

Each failure says what happened, with a button to act on it:

- **Too many conversations are replying at once**, or **your chat app did not answer**: **Try again** sends the message again.
- **The model refused**, a **rate limit**, or **pi stopped before the reply was finished**: pi's own words, and **Try again**.
- **A reply is still streaming**, from another tab: **Follow the reply** shows it.
- **This conversation continues in a terminal app**, opened from another tab: **Show the conversation** reads it again and shows where it went.
- **The connection dropped**: **Reconnect** shows what pi saved, and follows the reply if it is still streaming.
- **Your chat app did not start**: **Try again** starts it again, and **Open your chat app** shows its start steps and logs.

## When Home is not a chat

- Pi needs a model. With none from your admin and no key of your own, Home says so and links to **Settings > Secrets > AI agent**, where you can store an OpenAI-compatible address, model and key.
- When your admin turned chat off, or you may not use the pi chat template, Home is the Apps page.

## From the API

The chat is in the [API](/using/api/) under `/api/chat`, as you and only you. An app's own token cannot use it. The API does not create the chat app: it answers 404 when you have none and 409 when it is stopped.

```sh
id=$(uuidgen | tr A-Z a-z)
curl -N -H "Authorization: Bearer $JAVO_TOKEN" -H 'Content-Type: application/json' \
  -d '{"text":"What is in this folder?"}' https://javo.example.com/api/chat/conversations/$id/messages
curl -H "Authorization: Bearer $JAVO_TOKEN" https://javo.example.com/api/chat/conversations/$id
```

The reply streams as the AI SDK's UI message stream. `POST .../stop` stops a reply, `GET /api/chat/conversations` lists your conversations, and `GET /api/chat/status` says whether you may chat and what state your chat app is in.

A reply goes on when the request that sent it ends. While it streams, the conversation's `replying` is true and its messages end with the one it answers; `GET .../stream` follows the reply from its start, and answers 204 when nothing is streaming. Errors carry a `reason` (`ChatNotRunning`, `ChatNoApp`, `ChatBusy`, `ChatTooMany`, `ChatHeld` and so on) besides their title.

`POST .../terminal` starts your pi terminal app for the conversation, and makes it when you have none, then answers the app. While that app is not stopped, the conversation's `terminal.holds` is true, its messages are read from pi's file, and a message answers 409 with the reason `ChatHeld`. Stop the app (`POST /api/workspaces/<name>/stop`) to send messages again.
