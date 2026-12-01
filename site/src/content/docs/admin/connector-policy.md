---
title: Connector policy
description: Your organisation's own rules, written in Rego, that every connector call is checked against before it reaches the vendor.
sidebar:
  order: 10.7
---

Every call an agent makes through a [connector](/admin/connectors/) is checked against your organisation's rules before Tapas forwards it. The rules are [Rego](https://www.openpolicyagent.org/docs/policy-language) files, evaluated by Open Policy Agent (OPA) inside the gateway. With connectors on, the gateway needs rules: with none loaded, every connector call is denied.

OPA is enforcement; Frames are context and never carry a rule that must hold.

## When a call is checked

| When | Phase | What happens next |
|---|---|---|
| An agent calls a **read** tool | `read` | Checked before the call is forwarded to the vendor. |
| An agent calls a **write** tool | `propose` | Checked when the write is made into a plan the person approves in the browser. |
| The person approves the plan | `apply` | Checked again, with `input.approval` set, before the write is forwarded. |

Each check has one of three outcomes:

- **allow**: the call goes ahead.
- **deny**: the call stops, and the agent is told why, with the description of every rule that denied it: "Not allowed by the platform's policy: ...". A deny wins over everything else.
- **require_approval**: the call is held for its owner's approval in the browser. A read is turned into a plan, like a write. A write becomes a plan anyway. At `apply` the plan has already been approved, so a rule that still asks for approval denies the call: write such rules so they stop asking once the plan is approved (see below).

## What the rules see

Each check gives the rules one input document, the same shape at every phase. Who the person is comes from their verified Tapas token, never from what the agent sent.

```json
{
  "checkpoint": "tool_call",
  "phase": "apply",
  "who": {
    "person": "alice@example.com",
    "groups": ["recruiting"]
  },
  "agent": {
    "name": "helper",
    "app": "helper-1",
    "token": "t-1",
    "client": "claude-code",
    "scheduled": false
  },
  "where": {
    "connector": "gmail",
    "tool": "send_email",
    "mode": "write"
  },
  "what": {
    "arguments": {"to": "bob@example.com", "subject": "Interview on Friday"}
  },
  "findings": [],
  "approval": {
    "plan": "p-1",
    "by": "alice@example.com"
  }
}
```

| Field | What it is |
|---|---|
| `checkpoint` | Always `tool_call` for now. |
| `phase` | `read`, `propose` or `apply` (see above). |
| `who.person`, `who.groups` | The person the agent acts for, and their groups. |
| `agent.name` | The short name of the coding agent app that made the call; empty for a personal token. |
| `agent.app` | The name of the app the token belongs to; empty for a personal token. |
| `agent.token` | The id of the token that made the call. |
| `agent.client` | What the MCP client calls itself. The client chooses it, so use it for display, never to decide. |
| `agent.scheduled` | `true` when a scheduled job's token made the call. |
| `where.connector`, `where.tool` | The connector's short name and the tool called. |
| `where.mode` | `read` or `write`, as the admin marked the tool. |
| `what.arguments` | The tool's arguments, a JSON object. |
| `findings` | What detectors spotted in the arguments. No detector exists yet, so it is always empty; rules may already match on it. |
| `approval` | Only at `apply`: the approved plan and who approved it. Absent in the other phases. |

At `apply` the person approves in the browser, but `agent` is still the agent that proposed the plan, as recorded when it was proposed.

## Writing rules

The contract:

- Rules live in packages `tapas.rules.<name>`, such as `tapas.rules.email`. `tapas.admin.<name>` is kept for rules edited in Tapas later. Shared helpers go in `tapas.lib` or a package below it, such as `tapas.lib.groups`; they cannot hold `deny` or `require_approval`. Any other package is refused.
- A rule is a partial set named `deny` or `require_approval`: `deny contains ... if { ... }`.
- Each such rule carries a `METADATA` comment with a `title` and a `description`. The description is the sentence the person sees when the rule fires, and the title goes into the audit log.
- Each element of the set is an object with a non-empty `title` and `description`. Use `rego.metadata.rule()`, which is the rule's own METADATA.

A worked example: only the recruiting group may use the Greenhouse connector.

```text
package tapas.rules.greenhouse

# METADATA
# title: Only recruiting uses Greenhouse
# description: Greenhouse holds candidates' personal data, so only people in the recruiting group may use it through an agent.
deny contains rego.metadata.rule() if {
	input.where.connector == "greenhouse"
	not "recruiting" in input.who.groups
}
```

When `bob@example.com`, who is in `sales`, asks his agent to list candidates, the call stops with "Not allowed by the platform's policy: Greenhouse holds candidates' personal data, so only people in the recruiting group may use it through an agent." People in `recruiting` are not affected, and nor are other connectors.

### Approval only until approved

A `require_approval` rule fires at every phase it matches, including `apply`, where it would deny the approved call. Add `not input.approval` so it asks only before approval:

```text
package tapas.rules.email

send := {"send_email", "send_message", "send_draft"}

# METADATA
# title: Email sends need approval
# description: An email leaves the company in the person's name, so they approve each send in the browser first.
require_approval contains rego.metadata.rule() if {
	input.where.connector == "gmail"
	input.where.tool in send
	not input.approval
}
```

At `apply` you can also check the approval itself, such as `input.approval.by == input.who.person`.

## Testing rules

Test the rules with the OPA CLI, pinned to the version Tapas embeds, **v1.22.4**, so both read the rules the same way. Put tests in files ending in `_test.rego` next to the rules: Tapas skips those files when it loads the rules.

```sh
opa test -v path/to/rules/
```

`deploy/policy/examples/` in the Tapas repository has example rules (Greenhouse for recruiting only, approval for email sends, approval for Frames changes by their owner) with their tests, a good start for your own.

## Loading the rules

Tapas reads the `.rego` files at the top of `connectors.policy.rulesDir`, an absolute directory; subdirectories, files starting with a dot and `_test.rego` files are skipped. With the Helm chart, give the rules in one of two ways (exactly one, or the chart refuses to render):

**Inline**, in your values. The chart puts them in the ConfigMap `javo-connector-policy`:

```yaml
config:
  connectors:
    enabled: true
connectorPolicy:
  rules:
    greenhouse.rego: |
      package tapas.rules.greenhouse
      ...
```

or from files: `--set-file 'connectorPolicy.rules.greenhouse\.rego=greenhouse.rego'`.

**From a ConfigMap you manage**, such as one ArgoCD syncs from a GitOps repository of rules, in the release's namespace:

```yaml
config:
  connectors:
    enabled: true
connectorPolicy:
  configMap: tapas-connector-rules
```

Either way the gateway mounts the ConfigMap at `/etc/javo-policy`, and the chart sets `connectors.policy.rulesDir` to it unless you set it yourself.

Changing the rules needs no restart. Kubernetes updates the mounted files about a minute after the ConfigMap changes, and the gateway reads the directory every 10 seconds and loads what changed. A change that does not load (a syntax error, a rule breaking the contract) is logged with the reason, and the last rules that loaded stay in force. Each loaded rule set has a revision, a short hash of its files' names and contents, which the log names when rules load and each decision records.

## Fail closed

Every one of these denies the call:

- No rules have loaded since the gateway started: the directory is missing, unreadable or has no `.rego` files, or the first rules do not load.
- Evaluating the rules fails, or takes more than 2 seconds.
- A `deny` or `require_approval` element has no title or description, or the rules give an answer of any other shape.
- `require_approval` at `apply` (see above).
- The record of which agent proposed a plan cannot be read when it is applied.

Rules are refused when they load (and the last good ones stay) when:

- a file does not parse;
- a package is outside `tapas.rules.<name>`, `tapas.admin.<name>` and `tapas.lib`;
- a `deny` or `require_approval` rule has no METADATA title and description, is not a partial set (`contains`), is a `default` rule, or sits in `tapas.lib`;
- a rule uses a built-in that reaches outside the gateway: `http.send`, `net.lookup_ip_addr` or `opa.runtime` (the network and the gateway's environment).

## Where decisions are recorded

Each connector call's row in the audit log carries the decision, next to the tool, the outcome and the agent:

| Field | What it is |
|---|---|
| `policy` | `allow`, `deny` or `require_approval`; empty when the policy was not asked. |
| `policyRules` | The titles of the rules that decided it. |
| `policyRevision` | The revision of the rules that decided it. |

A denied call's outcome is `denied_policy`. The arguments are never recorded.
