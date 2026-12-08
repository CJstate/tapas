---
title: App thumbnails
description: Optional screenshots on app cards.
sidebar:
  order: 11
---

With thumbnails on, an app's owner (or a platform admin) can upload a PNG or JPEG screenshot, shown on the app's card to everyone who may open the app. Off, cards show the logo of the app's kind.

```yaml
config:
  thumbnails:
    enabled: true
```

Uploads are checked by their bytes (not their name), encoded again, shrunk and stored in the database. An upload may be at most 4 MB and 16 megapixels. The gateway decodes at most `config.api.limits.thumbnailDecodes` uploads at once (4 by default); one beyond that is asked to try again in a moment. Removing a thumbnail brings the logo back.

## Pictures a coding agent draws

With thumbnails on, a coding agent gives each app it builds a card picture: a simple drawing of the app's main screen in Tapas's colors, with no text, so the cards of agent-built apps look like one set. It is a drawing, not a screenshot. The agent writes an SVG, renders it to a PNG with `resvg` (part of the agents environment) and uploads it with its own token through the same route, with the same checks. Apps a person creates get no picture until someone uploads one.

The agent's token may set a picture on its owner's apps that hold no secret. It cannot remove one. The owner replaces or removes the picture on the app's page, as with any other.
