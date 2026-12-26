---
title: Show downloads
description: Follow show downloads, see how season packs are settled and fix stuck ones.
level: Setup
---

See what is downloading, how finished episodes are placed and what to do when a download goes wrong. Everyone signed in can open Downloads. Members see only what they asked for; the actions below need the owner or an admin.

When HolyArrs chooses a release, it sends it to a **Downloader** and watches it until each episode is in your Library. The tabs, **Mark failed** and **Remove** all work as on [Movie downloads](../movies/downloads.md).

## Watch your downloads

1. Open **Downloads** in the menu.
2. Find the row for your show.

You should see the show and its episodes, like "S01E02 The Mill" or "S01E01-E03, 3 episodes", with progress, speed and Downloader.

Open **The episodes it covers** to see each episode's state: downloading, importing, in the Library, looking for another copy, or needing a decision.

**Mark failed** and **Remove** act on the whole download. For a pack, that is every episode in it.

## What happens when a download finishes

1. HolyArrs reads each file's name and works out its episodes.
2. A file with no show name, like `S01E02.mkv`, takes the show from its folder or the release name. A file that names another show is refused.
3. HolyArrs checks the disk keeps the free space set in **Settings > Naming**. If not, nothing is placed and the episodes wait for you.
4. Each file goes into its season folder under the name your patterns give it.

You should see this in your Library:

```
Copper Valley (2025)/Season 1/Copper Valley - S01E02 - The Mill 1080p WEB.mkv
Copper Valley (2025)/Season 1/Copper Valley - S01E02-E03 - The Mill + Flood 1080p WEB.mkv
Copper Valley (2025)/Specials/Copper Valley - S00E01 - Behind the scenes 1080p WEB.mkv
```

Torrent files are hardlinked when the download and the Library share a disk: they take no extra space and your Downloader keeps seeding. On another disk they are copied. A finished Usenet download is moved instead, which is instant on the same disk; if it can't be moved, it is copied. A Downloader marked read-only keeps its files. HolyArrs never writes over a file it did not put there.

:::tip
A download fills one Version. For a show kept in HD and 4K, each pack goes to its own Version's folder, for example `Copper Valley (2025)` and `Copper Valley (2025) [4K]`.
:::

## Watch a pack's first episodes while it downloads

A season pack can take hours. With this on, qBittorrent fetches the next episode first and the one after it second, and each episode joins your Library about a minute after its own file is complete. Openings, endings, previews, samples, specials and files in an extras or specials folder are not episodes, so they keep their usual place. It is off until you turn it on.

1. Open **Settings > Download Handling**.
2. Turn on **Import a pack's episodes as each one finishes** and save.

You should see finished episodes in your Library while the others still say downloading. The rest follow as they finish, and no episode is imported twice. qBittorrent keeps seeding.

- **Your own file priorities win.** If you set a priority on an episode in the torrent, HolyArrs leaves the order to you.
- **These wait for the whole torrent as before:** other Downloaders, hands-off mode, downloads a plugin checks, path pairs that place links, and torrents qBittorrent keeps in a separate folder until they are done.
- A read-only Downloader still imports early, but HolyArrs does not change its file order.

## Get a season pack a few episodes at a time

When the only release for a season is a whole-season pack, HolyArrs can take a few episodes from it at a time instead of the whole season. You keep the disk space for what you are about to watch.

1. Open the show and press **Edit**.
2. Under **Season packs**, choose **Get a few episodes at a time**.
3. Set **Episodes ahead**, for example 2, and save.

You can also change it in the **Season packs** row on the show's Library tab.

You should see the pack on **Downloads** with a line like "Season pack: episodes 1–2 (2 of 9 taken)". When those episodes are in your Library, the row says **Waiting for next episodes**.

More episodes come from the same pack in two ways:

- Press **Get the next 2 episodes** in the season's **Season tools**. HolyArrs takes that many more.
- Every 15 minutes HolyArrs asks your Plex, Jellyfin, Emby and Silo servers which episodes are watched, by anyone on that server. It then takes enough new episodes to keep your number unwatched ahead.

Good to know:

- This works with qBittorrent only. Usenet and the other Downloaders get the whole season as usual.
- Nothing is ever deleted for you. Watched episodes stay in your Library.
- Torrent pieces cross the edges between files, so qBittorrent also writes a little of the files next to the ones you take. That uses a little extra disk. Those part files are never placed in your Library.
- A pack is taken this way only when no single-episode release passes your Quality Rules. See [Search for shows](search.md#season-packs).

## Settle episodes in Review

An episode lands in **Review** (shown as Needs a decision in History) when HolyArrs ran out of releases, or a file it did not place already sits where the episode should go. After a failed download, **Keep waiting** under **When a download fails and nothing else passes** (Settings > Download Handling) keeps looking for the episode instead of sending it to Review.

When a file HolyArrs did not place already has the episode's name, the card offers two choices. **Keep the one there** links that file to the episode and changes nothing on disk. **Replace it** moves that file to Recently deleted, where you can bring it back, and imports the download in its place. If the import fails, the file goes back where it was. Neither choice is offered in a Look-only folder.

For one episode, pick one:

| Choice | What happens |
| --- | --- |
| Search again | Searches every Indexer now. |
| Choose a release by hand | Opens the release list on the show page. |
| Add to Turned down | For this episode only. |
| Stop looking | Turns **Keep up to date** off for this episode only. |

Stuck episodes from one pack share a card with **Search again for these episodes**, **Add the pack to Turned down** and **Stop looking for these episodes**. Each episode keeps its own buttons too.

## Choices

### When a season pack does not hold everything

HolyArrs settles each episode on its own:

- Episodes the pack holds go into the Library.
- Episodes it should have held but does not go back to looking. The release is turned down for those episodes only.
- Files for episodes this download was not meant to fill, and extras like samples or text files, are left alone and listed.
- A file worse than its release name said, or worse than your copy, is refused for that episode.

The row sums it up, for example "2 of 3 episodes in the library; S01E03 looks for another copy."

### Better copies

A better copy takes the old one's place. The old file moves to `.holyarrs-replaced` inside its Library folder and is removed after the holding days. If the new file cannot be placed, the old one comes back. A file holding two episodes stays until both have a better copy.

## If it does not work

**A download makes no progress.**
Cause: stalled past the time set in **Settings > Download Handling**.
Fix: check the Downloader and its VPN. HolyArrs marks it stalled, then searches again after **Try the next Release after (hours)**. It keeps the files and the release, so the same release can resume.

**A download failed.**
Cause: the Downloader or the files.
Fix: none needed. The release is turned down for every episode it was filling and removed from your Downloader, unless you turned that off. A failed pack makes HolyArrs search the whole season again. A failed single episode is searched on its own.

**HolyArrs stopped in the middle of an import.**
Fix: none needed. After a restart or power cut it finishes the import on its next run. Placed files are recognised and nothing is placed twice.

**Episodes wait in Review because of disk space.**
Fix: free space on the Library disk. HolyArrs looks at the disk every few minutes and imports the episodes on its own once they fit. To get another release instead, press **Search again**.

**A whole season came in although the show takes a few episodes at a time.**
Cause: the release went to Usenet or a Downloader other than qBittorrent.
Fix: none needed. To take packs a few episodes at a time, add qBittorrent in **Settings > Downloaders**.

**No new episodes come after you watch one.**
Cause: HolyArrs checks your media servers every 15 minutes, or the server is not connected.
Fix: wait a few minutes, or press **Get the next 2 episodes** in **Season tools**. Check the server in **Settings > Media servers**.

**A season pack stays on Waiting for next episodes.**
Cause: every episode ahead is still unwatched, so nothing more is needed yet.
Fix: none needed. Watch an episode or press **Get the next 2 episodes**.

## For experts

<details class="ha-more"><summary>Settings reference: Settings > Naming > Show names</summary>

| Setting | Default | Change it when |
| --- | --- | --- |
| Show folder pattern | `{title} ({year})` | Your media server wants another layout. Applies to shows added from now on. |
| `{title_first}` in a pattern | Not used. Puts the first letter of the sorted title in a name, such as `{title_first}/{title} ({year})` for A to Z folders. | You keep shows in letter folders. |
| A folder for each season | On | You want every episode in the show folder. A show's own **Season folders** choice in its Edit dialog wins over this. |
| Season folder pattern | `Season {season}` | You prefer `Season 01`, or the show name first (`{title} Season {season_padded}`). It takes `{title}`, `{sort_title}`, `{year}` and the ids. |
| Episode file name pattern | `{title} - {episode} - {episode_title} {quality}` | Your media server wants another name. |
| Folder for specials (season 0) | `Specials` | Your media server expects `Season 00`. |
| For shows ordered by air day | `{title} - {air_date} - {episode_title} {quality}` | Talk shows and news need another layout. |
| For shows ordered by running number | `{title} - {episode} - {absolute} - {episode_title} {quality}` | Anime needs another layout. |
| A file holding several episodes | First and last: `S01E02-E04` | Your media server reads another style. |
| Air day | Dashes: `2026-03-14` | You prefer dots or spaces. |
| Digits in a running number | 3: `007` | Short numbers need more leading zeros. |

`{episode}` gives `S01E02`, or `S01E02-E03` for a file with several episodes. `{episode_title}` joins several names with `+`. The examples under each pattern change as you type.

The same page sets the free space an import must leave (default and minimum 100 MB) and the holding days (default 7). 0 holding days never removes replaced files. **Deleted episodes** says what happens to an episode whose file a rescan finds deleted from disk: by default it is left as it is; **Stop looking for them** turns its Keep up to date off; **Look for them again** makes it wanted again.

</details>

<details class="ha-more"><summary>How file names become episodes</summary>

| File | Is |
| --- | --- |
| `Copper.Valley.S01E02.1080p.WEB.mkv` | Season 1, episode 2 |
| `Copper.Valley.S01E02E03.1080p.WEB.mkv` | Episodes 2 and 3 |
| `The.Late.Lamp.Show.2025.03.14.mkv` | The episode that aired that day |
| `[Group] Starfall Kitchen - 112.mkv` | Running number 112 |

</details>

<details class="ha-more"><summary>How a pack is taken a few episodes at a time</summary>

1. HolyArrs adds the pack to qBittorrent stopped. For a magnet link it waits until qBittorrent knows the file list.
2. It matches each file to an episode by its name. Files outside the window are set to not download, the window's files to download.
3. It starts the torrent. If any step fails, the torrent is removed without its data and the next release is tried.
4. **Get the next episodes** and a watched episode switch on the next files in episode order. The torrent is never added again. Only aired episodes that **Keep up to date** covers are switched on.

The window is the number of switched-on episodes nobody has watched yet. Plex is read with the owner's account, so it counts what the owner watched. Jellyfin and Emby count every user. Silo counts every episode anyone played to the end. Packs with several seasons are never taken this way. **A season pack is taken when** and **Season pack or single episodes** on **Settings > Searching** do not apply to these shows: a single episode always comes first. If the torrent is removed from qBittorrent, the episodes not yet in your Library go back to looking.

</details>

## Related

- [Search for shows](search.md)
- [Organise shows](organise.md)
- [Movie downloads](../movies/downloads.md)
