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
- **Build with Pi**, beside the empty box, takes what you typed and starts a pi coding agent app instead, so you can watch pi work in a terminal. It is also in New app and the search palette.

Everything Home used to show is on the **Apps** page: what needs your attention, the running count, storage notices, your apps and **Try a sample**. The Apps item in the sidebar counts what needs you. Jobs are on the **Jobs** page.

## Your chat app

Chat runs in an app of your own, **pi chat**, which Home creates. Opening Home starts nothing. Your first message creates the app, or starts it when it is stopped, shows its start steps, and sends the message once it runs. That takes a minute the first time.

The chat app shows in Apps like any other app, with no **Open**: it has no page of its own, and its address refuses everyone. It is never shared. It stops when unused like your other apps, and the next message starts it again. Each conversation is a pi session in `~/.pi/agent/chat-sessions`, apart from the terminal's, and pi works in the starter project's folder. Pi runs its tool calls without asking, as it does in the terminal.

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
