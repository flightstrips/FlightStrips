---
title: Recorded data and privacy
description: What Playback stores about a session, who can see it, how long it is kept and how to delete it.
sidebar:
  order: 4
---

This page describes sessions stored on the FlightStrips server. Logs you open without uploading stay in your browser.

## What is stored

A recorded session includes:

- your CID and callsign, and when the session started and ended;
- radar positions of all aircraft EuroScope receives, not only those on your board;
- flight plans, including route and remarks;
- values controllers assign to those aircraft, such as cleared altitude, heading and squawk;
- strip and board changes at your airport, including which position owns a strip and the remarks in pilots' PDC requests;
- the controllers online on that board, with callsign and position;
- weather, ATIS letters and the arrival sequence (AMAN).

An uploaded log includes your CID, the start and end times, radar positions and flight plans, with the file name as the session name.

Audio, private messages, VACS data, sign-in tokens, passwords, email addresses and local IP addresses are not stored in a recording.

The plugin keeps unsent data, data the server refused, and a small part of sent sessions, in the `session-recordings` folder beside the plugin on your computer.

### Radio audio on your PC

The plugin can also save your TrackAudio sound while it records a session. This is off until you turn it on, and the audio is never uploaded. It needs Windows 11.

To turn it on, select **Record radio audio** in the FlightStrips panel in EuroScope. In plugin versions later than 2.11.0, it is under **Settings**. Select it again to stop immediately. Your session recording continues.

When it is on, the plugin saves:

- what you hear in TrackAudio, which includes the voices of pilots and other controllers;
- your microphone while you transmit with push-to-talk in TrackAudio. Anything you say without push-to-talk is not saved;
- when each transmission started and ended, its frequencies, and the callsigns TrackAudio shows.

Sound from other programs is not saved. Windows shows that EuroScope uses your microphone while TrackAudio is connected to voice. You do not hear yourself.

The files are in the `session-audio` folder beside the plugin, in one folder per session. The plugin deletes a session's audio when its newest file is more than 30 days old. It checks when EuroScope starts and every six hours while it runs, also when the setting is off. If you stop using the plugin, or want to delete the audio earlier, delete the folder yourself. Deleting a session in Playback does not delete the audio on your PC.

### Strip changes without a recorded session

FlightStrips also stores strip and board changes with your CID when your plugin is connected to a live board but does not record the session, for example after you stop recording or with a plugin older than 2.9.0. They do not appear in **My sessions**, so you cannot delete them there. They are normally deleted after about two days. They can stay longer if an earlier session of yours on the same position never got an end, for example after a crash.

### Other controllers in your recording

A recording also contains the work of the other controllers in your session. Some actions, such as decisions about the arrival sequence, include the CID of the controller who made them. In the same way, your work can be part of a recording that belongs to another controller.

## Who can see it

In Playback, only you and the controllers you approve can open your sessions. See [Share sessions](/playback/share-sessions/). FlightStrips logs access requests, your answers, and which shared sessions a controller opens.

Recordings that belong to other controllers can contain your work, and those controllers decide who can open them. You do not see who has access, and you cannot remove your work from them.

## How long it is kept

- A recorded session is deleted 365 days after it ended.
- An uploaded log is deleted 365 days after you last uploaded it.
- The strip and board changes behind a session are deleted within a few days after that.

You cannot undo a deletion. FlightStrips keeps the ID of the deleted session with your CID, so that the plugin cannot add it again. Copies can remain in database backups for a time.

## Delete a session

Wait until the session has ended. Then open **My sessions**, select the bin icon next to the session and confirm with **Delete**.

:::caution[Deleting during a session]
If you delete a session that is still being recorded, the rest of it cannot be replayed. Strip and board changes made after you delete it are still stored until they expire.
:::

Deleting your session does not remove recordings that belong to other controllers, even when they cover the same time.

## Turn recording off

To stop saving radio audio, clear **Record radio audio** in the FlightStrips panel. In plugin versions later than 2.11.0, it is under **Settings**. The rest of this section is about the session recording.

You can [stop the recording](/playback/#stop-recording-a-session) each time you control. There is currently no setting to turn recording off for good. Making recording a choice is tracked in [issue 1383](https://github.com/flightstrips/FlightStrips/issues/1383). You can also delete your sessions afterwards. This does not remove [strip changes stored without a recorded session](#strip-changes-without-a-recorded-session).

For how FlightStrips handles data in general, see [Data handling](https://flightstrips.dk/data-handling) and the [Privacy policy](https://flightstrips.dk/privacy).
