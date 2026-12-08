---
title: Chat with pi
description: Home is a chat with pi, the coding agent. Ask it to build or explain something, watch the reply stream in, and stop it any time.
sidebar:
  order: 1
---

Home is a chat with pi, the same coding agent as the pi coding agent app, with the same model. Type what you want built or explained and press Enter. Shift+Enter starts a new line.

- The first message opens the conversation at its own address (`/chat/<id>`), so reloading the page or going back keeps it.
- The reply streams in: pi's text, its reasoning (folded, open it to read), and each tool call it makes as a row you can open to see what it sent and what came back.
- A call to a connector names the service and the action, with the service's logo, and says whether it reads or writes.
- A change pi asks to make through Tapas or a connector waits for you: the chat shows the same card as **Approvals**, and you approve or decline it there. When you decide on the card, the chat tells pi what you decided, and pi goes on. A decision made on the Approvals page or in another tab shows on the card too, but pi isn't told: send a message to go on. If pi stops waiting before you decide (you stop its reply, for example), the request is withdrawn and can't be approved; ask pi again.
- A call the platform's policy blocked says so, with the policy's reason, apart from calls that failed. Asking again gets the same answer: change the request, or ask an admin about the policy.
- While a reply streams the box is locked, and its button stops pi. Stop ends the reply where it is.
- **New chat** in the header goes back to an empty Home. The header also shows the open conversation's title, the start of its first message.
- **Conversations** in the header lists your past conversations, the most recent first. Pick one to reopen it where you left off.
- Reloading the page while a reply streams, or losing the connection, does not lose the reply: pi goes on, and the chat shows what pi wrote so far and follows the rest.
- **Build with Pi**, beside the empty box, takes what you typed and starts a pi coding agent app instead, so you can watch pi work in a terminal. It is also in New app and the search palette.

Everything Home used to show is on the **Apps** page: what needs your attention, the running count, storage notices, your apps and **Try a sample**. The Apps item in the sidebar counts what needs you. Jobs are on the **Jobs** page.

## Your chat app

Chat runs in an app of your own, **pi chat**, which Home creates. Opening Home starts your chat app in the background when it is stopped, so pi is ready sooner and your conversations list without waiting; an admin can turn that off. Home never creates the app unasked: until you have one, it shows **Set up your chat with pi** with a **Create chat app** button. Focusing or typing in the message box also creates it, or starts it when it is stopped. Your first message waits for it, showing its start steps, and is sent once it runs. That takes a minute the first time.

The chat app shows in Apps like any other app, with no **Open**: it has no page of its own, and its address refuses everyone. It is never shared, and you have one: creating a second is refused, since chat would not know which to use. To start over, delete it in Apps: your conversations stay, in your home folder, and a new chat app finds them.

It stops when unused like your other apps. A reply that is streaming counts as use, however long it takes and whether or not a page shows it, so the app never stops in the middle of one. When it has stopped, the next message starts it again and is sent once it runs, and **Conversations** offers to start it. Each conversation is a pi session in `~/.pi/agent/chat-sessions`, apart from the terminal's, and pi works in the starter project's folder. Pi runs its tool calls without asking, as it does in the terminal.

## When something goes wrong

Each failure says what happened, with a button to act on it:

- **Too many conversations are replying at once**, or **your chat app did not answer**: **Try again** sends the message again.
- **The model refused**, a **rate limit**, or **pi stopped before the reply was finished**: pi's own words, and **Try again**.
- **A reply is still streaming**, from another tab: **Follow the reply** shows it.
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

A reply goes on when the request that sent it ends. While it streams, the conversation's `replying` is true and its messages end with the one it answers; `GET .../stream` follows the reply from its start, and answers 204 when nothing is streaming. Errors carry a `reason` (`ChatNotRunning`, `ChatNoApp`, `ChatBusy`, `ChatTooMany` and so on) besides their title.
