---
title: Ask for a title
description: Ask for a movie, show or music, follow its progress and take it back.
level: Start
---

Ask for a movie, show or music that is not in the Library. The owner or an admin decides.

## Ask for a movie

1. Open **Search**, or press **Ask for something** on the Requests page.
2. Find the movie and press **Ask**.
3. If you see a **Quality** row, pick the copy you want, such as **Standard** or **4K**. A copy already in the Library shows **In library**.

You should see it on the Requests page as **Waiting for approval**.

## Ask for a show

1. Find the show in **Search** and press **Ask**.
2. Pick the whole show, or tick the seasons you want.
3. If you see a **Quality** row, pick the copy you want.

The whole show means every season except specials, plus seasons that come out later. If the show is already in the Library, you can tick only the seasons it neither keeps nor has in full.

A request, by hand or from a Plex or WeTrakr watchlist, leaves out seasons that already have a file on disk for every aired episode in the copy you ask for, whatever **Keep up to date** says. Also:

- In a **Look only** folder, where HolyArrs never downloads, a request for the whole show leaves out seasons that haven't started yet once a season is on disk.
- A season still airing counts as there once its aired episodes are. If **Keep up to date** is off for the show or that season, its later episodes come once an admin turns it on for both.
- If you get both copies, a season is left out only when both copies have it. Anime gets only the standard copy when **4K copy** under **Anime** is **Never**, so there the standard copy alone counts.

## Ask for music

1. Open **Search** and switch to **Music**.
2. Find the artist and press **Ask**.
3. Pick all albums, or tick the albums you want.

Albums already in the Library cannot be ticked. For an artist already in the Library, ask for missing albums from the artist page.

## From an outside list

An outside list can make requests instead of adding titles to the Library: open **Settings > Lists & Tracking**, change the list and turn on **Make Requests instead**. They are made in the name of the person who last saved the list and follow that person's approval rules. A title the list has already requested, or that someone else asked for, is not requested again, so a declined or removed request stays that way.

## Your own accounts

Under **Settings > Account** you can link your own accounts. Each shows once the owner has set it up:

- Trakt or Simkl, to bring in what you watch there.
- WeTrakr, to keep your requests and watchlist in step.
- Your media server, to mark what you request as a favourite once it arrives.

## Take it back

While a request waits, open it on the Requests page and press **Take back**. You can ask again later.

## Choices

### When someone already asked

You join their request. Joining is free, does not use your weekly limit, and gets you the same news. If their request still waits and you want more seasons or albums, it grows to include yours.

### What each state means

| State | Meaning |
|---|---|
| **Waiting for approval** | Nobody has decided yet |
| **Approved** | Added to the Library |
| **Searching**, **Downloading**, **Importing** | HolyArrs is getting it |
| **Ready to watch** | Files are in. For a show: every aired episode of the asked seasons. For music: every track of the asked albums |
| **Declined** | You see the approver's reason |

You get a message on the Requests page when a request is approved, declined or ready. If the owner set up [alerts](../users/alerts.md), it can also come by Discord or email.

## If it does not work

**Symptom:** "Your account can't ask for titles yet."
**Cause:** your account lacks the right to ask. **Fix:** ask the owner.

**Symptom:** "You have used your 10 movie requests this week."
**Cause:** you hit the weekly limit for that kind. The message says how long to wait. **Fix:** wait, or ask for another kind. Movies, shows and music have separate [weekly limits](settings.md#set-weekly-limits).

**Symptom:** a season or album cannot be ticked.
**Cause:** it is already in the Library.

**Symptom:** a title shows **On** and a server's name, with no **Request** button, or a request says it is already on that server.
**Cause:** the owner counts that Plex, Jellyfin or Emby library as owned, so the title is there to watch. **Fix:** watch it there. For a show you can still pick the seasons the server lacks. See [Count libraries as owned](../library/media-servers.md#count-libraries-as-owned).

## Related

- [Approve or decline](approving.md)
- [Weekly limits and Request rules](settings.md)
