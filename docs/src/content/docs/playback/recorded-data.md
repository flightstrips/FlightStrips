---
title: Recorded data and privacy
description: What Playback stores about a session, who can see it, how long it is kept and how to delete it.
sidebar:
  order: 4
---

This page describes sessions stored on the FlightStrips server. Logs you open without uploading stay in your browser.

## What is stored

FlightStrips stores:

- your CID and callsign, and when the session started and ended;
- radar positions of all aircraft EuroScope receives, not only those on your board;
- flight plans, including route and remarks;
- strip and board changes at your airport, and which controller made them.

It does not store audio, private messages, VACS data, sign-in tokens, passwords, email addresses or local IP addresses in a recording.

A recording also contains the work of the other controllers in your session. Their CIDs can appear in the strip and board changes. In the same way, your changes can be part of a recording that belongs to another controller.

## Who can see it

Only you and the controllers you approve can open your sessions in Playback. See [Share sessions](/playback/share-sessions/).

## How long it is kept

- A recorded session is deleted 365 days after it ended.
- An uploaded log is deleted 365 days after you last uploaded it.
- The strip and board changes behind a session are deleted within a few days after that.

Deletion is permanent.

## Delete a session

Open **My sessions**, select the bin icon next to the session and confirm with **Delete**. You cannot undo this.

Deleting your session does not remove recordings that belong to other controllers, even when they cover the same time.

## Turn recording off

There is currently no setting to turn recording off. Making recording a choice is tracked in [issue 1383](https://github.com/flightstrips/FlightStrips/issues/1383). Until then, you can delete your sessions afterwards.

For how FlightStrips handles data in general, see [Data handling](https://flightstrips.dk/data-handling) and the [Privacy policy](https://flightstrips.dk/privacy).
