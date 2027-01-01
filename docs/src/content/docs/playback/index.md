---
title: Session playback
description: Replay the radar and strip board from a recorded controller session, and find out who can use Playback.
sidebar:
  label: Overview
  order: 1
---

FlightStrips Playback replays a controller session after the event. It shows the radar traffic and the FlightStrips board together on one timeline, so you can see what each strip looked like at any moment.

Open it at [playback.flightstrips.dk](https://playback.flightstrips.dk). Use it to debrief after a busy evening, review training, or find out how a situation developed.

:::caution[Live sessions are recorded automatically]
While you are signed in to the FlightStrips plugin and control on the live network, your session is recorded. There is currently no setting to turn this off. See [Recorded data and privacy](/playback/recorded-data/) for what is stored and how to delete it.
:::

## Who can use it

| You want to | You need |
| --- | --- |
| Replay your own sessions | To sign in with the VATSIM account you use in the FlightStrips plugin |
| Replay another controller's sessions | To sign in with VATSIM, and that controller's approval |
| Save a EuroScope log to your account | To sign in with VATSIM; the plugin is not required |
| Open a EuroScope log from your computer | Nothing; the file stays in your browser and you do not need to sign in |

## Which sessions are recorded

The plugin starts recording by itself when all of these are true:

- you use plugin version 2.9.0 or later and are signed in to it;
- EuroScope has a direct connection to the live network, and the plugin's session mode is **LIVE**;
- you are connected as a controller, not as an observer.

EuroScope shows **Session recording started (radar and FlightStrips activity).** when recording begins. Recording ends when you disconnect, change callsign, sign out of the plugin, or one of the conditions above no longer applies. After 47 hours, the plugin ends the recording and starts a new one. If you run several EuroScope windows with proxy connections, only the main one records.

Sweatbox, EuroScope playback, observer and proxy connections are not recorded.

Session recordings contain no audio. You can choose to also [save your radio audio on your own PC](/playback/recorded-data/#radio-audio-on-your-pc). It is off until you turn it on, and you cannot play it in Playback yet.

Plugin versions 2.9.0 and 2.9.1 also recorded proxy connections. Update to 2.9.2 or later to avoid this.

The strip board is available for the parts of a session where the plugin showed **Connected**. The web app does not need to be open. Otherwise the session contains radar only.

## Next steps

- [Replay a session](/playback/replay-sessions/)
- [Share sessions](/playback/share-sessions/)
- [Recorded data and privacy](/playback/recorded-data/)
