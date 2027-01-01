# Push notifications

Humagen reaches a person's phone or computer while the console is closed, and
shows on the app's icon how many things wait for them. It is on wherever the
server has an https address: there is no account to create at Apple or Google
and no key to configure.

## Turn it on for a device

1. On an iPhone or iPad, open Humagen in Safari, choose Share, then Add to
   Home Screen, and open it from there. It needs iOS or iPadOS 16.4 or later,
   and only an app on the Home Screen may show notifications. On Android and on
   a computer the browser is enough, and installing the app adds the number on
   its icon.
2. Go to Settings, Notifications, and turn on Notifications on this device.
   Allow them when the browser asks.
3. A notification says that they are on. It came the whole way, from the
   server through the push service, so what follows will too.

Each device is turned on by itself. What reaches it, and when, follows the
settings on the same page: Immediately, Digest or Off for each kind, and quiet
hours. Nothing from before a person's first device was turned on is sent.
Pressing a notification opens its update in Humagen; a console that is already open goes there and
keeps what was being written.

## What the lock screen says

Anyone near a phone can read a notification on it, so one says only what kind of
update came, such as "An approval is waiting" or "A question is waiting". Pressing
it opens the update.

To see which agent it is and what it asks, turn on Details in notifications on the
same page and save. It is off until a person turns it on, and holds for every device
they turned notifications on for, a computer that shows them while the console is
open included. A device set to hide previews hides the text either way.

## Signing out

Signing out stops notifications on that device. A session that ends by itself
does not: the person's own permissions decide what is sent, and are checked
each time. When someone else signs in on the same device and has notifications
on, it is theirs and gets nothing more for the person before.

## The number on the icon

It is the number on the bell: open Urgent and Normal alerts on sessions, or
held calls waiting for an answer, whichever is more. An open console keeps it
current. While it is closed, each notification brings the new number. The
number does not go down by itself when something is handled on another device:
Apple ends a site's permission when a push shows nothing, so Humagen never
sends one only to change the number. It is right again at the next
notification, or when the app is opened.

## Settings

```yaml
api_version: humagen/v1
kind: System
metadata:
  name: company
spec:
  server:
    public_url: https://humagen.example.test
  notifications:
    push:
      enabled: true
      contact: mailto:ops@example.test
```

| Field | Meaning |
|-------|---------|
| `enabled` | Whether push notifications are sent. Left out, on |
| `contact` | Who a push service may write to about this server: an https URL or a `mailto:` address. Left out, `server.public_url` |

With no `contact` and a `public_url` that is not https, such as a local
preview, none are sent and the log says so at start.

The server needs to reach these hosts over HTTPS, and sends to no other:
`*.push.apple.com` (Safari, and every browser on an iPhone),
`fcm.googleapis.com` (Chrome), `*.push.services.mozilla.com` (Firefox) and
`*.notify.windows.com` (Edge). `HTTPS_PROXY` applies.

A person can turn it on when the authorization policy grants them a role by
name, as for [email](email-notifications.md): each notification is checked
against the policy while they are away, and a role that came only with their
sign-in groups is not known then. For anyone else, a computer shows
notifications while the console is open in the background, and a phone says
that it cannot.

## What is sent

A notification holds the product's name, what kind of update came or how many a
digest holds, the address it opens, and the number for the icon. With Details in
notifications on, it holds the update's subject in place of its kind. It is
encrypted for the one device (RFC 8291), so a push service sees which device
it is for, when, and how long it is, never what it says.

`branding.copy` can replace the words of each kind: `pushNotifications.kinds.approval`
and the rest, and `pushNotifications.other` for one with no words of its own.
`{name}` in them is the product's name.

The server signs with a key pair of its own (RFC 8292), made the first time it
is needed and kept in the state store. Devices are tied to it: after a state
store is lost, each device registers again the next time its console opens.
A device's address and keys stay in the state store too, and are never logged
or returned by the API. A person keeps at most 20 devices; one more replaces
the one seen longest ago.

## Delivery

The leader sends, with the same queue, claims and retries as email, so two
processes never send to one person at once. Before each one it reads the
person's permissions, settings, quiet hours and access to the update again. It
goes to every device of the person, and is delivered once one has it. When
none does, it is tried again a minute later under the same ID, which replaces
rather than repeats it, until the update is two days old. A device its push
service says is gone is forgotten.

Acknowledgments are separate from the console's and email's, and none of them
changes the inbox.

## When nothing arrives

- **The switch says the browser blocks notifications.** Allow them for the
  site in the browser's or the device's settings, then turn it on again.
- **It says notifications cannot be sent to this device here.** Push is off on
  the server, or the policy grants the person nothing by name.
- **It says they could not be turned on.** The device's push service refused
  or could not be reached. The server's log names the service and its reason.
- **It is on and still quiet.** Check that the kinds you expect are not Off,
  and quiet hours. A new person starts with approvals, questions and urgent
  alerts on Immediately, and normal alerts in an hourly digest.
