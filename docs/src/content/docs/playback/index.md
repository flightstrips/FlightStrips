---
title: Session playback
description: Replay the radar and strip board from a recorded controller session, and find out who can use Playback.
sidebar:
  label: Overview
  order: 1
---

FlightStrips Playback replays a controller session after the event. It shows the radar traffic and the FlightStrips board together on one timeline, so you can see what each strip looked like at any moment.

Open it at [playback.flightstrips.dk](https://playback.flightstrips.dk). Use it to debrief after a busy evening, review training, or find out how a situation developed.

:::caution[Plugin 2.11.0 and older records automatically]
Later versions [ask you first](#choose-what-is-recorded). In 2.11.0 and older, your session is recorded while you are signed in to the FlightStrips plugin and control on the live network, and you cannot stop it. See [Recorded data and privacy](/playback/recorded-data/) for what is stored and how to delete it.
:::

## Who can use it

| You want to | You need |
| --- | --- |
| Replay your own sessions | To sign in with the VATSIM account you use in the FlightStrips plugin |
| Replay another controller's sessions | To sign in with VATSIM, and that controller's approval |
| Save a EuroScope log to your account | To sign in with VATSIM; the plugin is not required |
| Open a EuroScope log from your computer | Nothing; the file stays in your browser and you do not need to sign in |

## Which sessions are recorded

The plugin can record a session when all of these are true:

- you use plugin version 2.9.0 or later and are signed in to it;
- EuroScope has a direct connection to the live network, and the plugin's session mode is **LIVE**;
- you are connected as a controller, not as an observer.

EuroScope shows a message that starts with **Session recording started** when recording begins. Recording ends when you stop it, disconnect, change callsign, sign out of the plugin, or one of the conditions above no longer applies. After 47 hours, the plugin ends the recording and starts a new one. If you run several EuroScope windows with proxy connections, only the main one records.

Sweatbox, EuroScope playback, observer and proxy connections are not recorded.

Session recordings contain no audio unless you choose it. You can [save your radio audio on your own PC](/playback/recorded-data/#radio-audio) and, as a second choice, upload it to play it in Playback. Both are off until you turn them on.

Plugin versions 2.9.0 and 2.9.1 also recorded proxy connections. Update to 2.9.2 or later to avoid this.

The strip board is available for the parts of a session where the plugin showed **Connected**. The web app does not need to be open. Otherwise the session contains radar only.

## Choose what is recorded

You need a plugin version later than 2.11.0. When you connect, it asks **Record this session?**

- **Record**: the session is uploaded while you control, from the moment you connected. If you have unsaved sessions just before it, with breaks of less than 10 minutes, the question says so, and they are uploaded too.
- **Not now**, or no answer: the session is not recorded. Its radar and any radio audio stay on your computer, and its strip changes on the FlightStrips server, for 30 days, so you can still decide to save it.

Your answer also applies after you change position or reconnect within 10 minutes. After a longer break, or after you restart EuroScope, the plugin asks again.

You can change your mind while you control, for example to show something to a mentor. Select the record button at the top of the FlightStrips panel, then **Start recording**. The session is then recorded from its start, not from that moment. Your sessions before it, for example on other positions, are saved too if each break was less than 10 minutes.

If you did not record the session, the plugin asks **Save your session?** shortly after you disconnect. It does not ask while you control.

- **Save**: the whole session is uploaded and appears in Playback. Keep EuroScope open until it is uploaded, or it continues the next time you start EuroScope.
- **Discard**: the session is deleted from your computer and from FlightStrips, with its radio audio. You cannot undo this.
- **Later**: the plugin asks again the next time you start EuroScope.

A session you neither save nor discard is deleted 30 days after it ended. See [what is kept of it](/playback/recorded-data/#sessions-you-did-not-save).

## Stop recording a session

You need a plugin version later than 2.11.0. The record button at the top of the FlightStrips panel in EuroScope shows whether you are being recorded, also when the panel is minimized:

- a ring with a red center and **REC**: your session is being recorded;
- a crossed-out ring: it is not.

You see no button when there is nothing to record, for example as an observer.

To stop, select the button and then **Stop recording**. Radio audio stops too. What was recorded until then is kept as a session in Playback, and you can [delete it](/playback/recorded-data/#delete-a-session) there. FlightStrips still stores [strip and board changes](/playback/recorded-data/#strip-changes-without-a-recorded-session) while you control. To continue, select the button and then **Start recording**. This creates a new session; the time in between is missing.

Recording stays stopped when you change position, sign out of the plugin for a while, or reconnect within 10 minutes. After a longer break, or after you restart EuroScope, the plugin asks again.

## Next steps

- [Replay a session](/playback/replay-sessions/)
- [Share sessions](/playback/share-sessions/)
- [Recorded data and privacy](/playback/recorded-data/)
