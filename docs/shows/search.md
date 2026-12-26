---
title: Search for shows
description: How HolyArrs finds episodes and season packs, and how to search or pick a release yourself.
level: Setup
---

HolyArrs finds each aired episode by itself. Here you search on demand, pick a release by hand and tune season packs. Only the owner and admins see these screens.

A **release** is one copy offered by an Indexer, such as `Copper.Valley.S01E02.1080p.WEB-DL`. Each episode has its own place in each Version, so one episode can be in the Library while the next is still missing.

## Search from the show page

1. Open the show.
2. Press **Search now** at the place that fits:

   | Where | Searches |
   | --- | --- |
   | Top of the show | Every season that still needs episodes and has **Keep up to date** on. With the show off, it starts nothing and says to turn the show on; with only off seasons missing episodes, it says to turn those seasons on. |
   | A season | A season pack if the whole season is missing, otherwise each missing episode. |
   | An episode | That episode. Says **Find a better copy** when your copy is below Good enough. |

You should see the episodes on **Downloads** within a minute, and in the **Searches** block on Home, for example "Searching for Copper Valley S01E02".

## Choose a release yourself

1. Press **Choose a release** on a season or an episode. HolyArrs searches every Indexer and picks nothing.
2. Read the list, best first. Each release has a label:

   | Label | Means |
   | --- | --- |
   | Recommended or Would be chosen | The one HolyArrs would pick. |
   | Previously chosen | This release was picked earlier. Check **Downloads** for its status. |
   | Passed over | Passed the Quality Rules, lost to a better one. |
   | Turned away by the rules | Failed the Quality Rules, or matched no episode. |
   | Turned down | Someone said never to pick it. |

3. Press **Pick** on the one you want. If the list shows **Choose**, press it and review the confirmation dialog. For a season pack, the dialog lists the episodes it fills.

**Good matches** can include previous choices. If every release shown was already chosen, switch to **All** to review any releases that did not pass.

You should see the episodes on **Downloads**. Each release lists the episodes it holds, its Indexer, size, seeders, points, rank and the reasons that decided it.

If the release failed the rules, **Pick** shows the reasons in the row. Press **Pick anyway** to send it. In the **Choose** dialog, the override button says **Choose anyway**. The dialog also warns when the episode has not aired or you already have a good enough copy.

On a season's list, **Choose anyway** also takes a release named for the show with only a site word before it (such as `Watch`), a release tag after it (such as `Uncut`) or its own group beside it. The release must still name a season or episode. A show with a one-word name is never loosened, and a name that belongs to another show in your library is refused.

:::tip
**Turn down** on an episode's list turns the release down for that episode only. On a season's list it covers every episode the release holds.
:::

## What HolyArrs does by itself

An episode is looked for only when **Keep up to date** is on for the show, its season, the episode and the Version.

| When | What happens |
| --- | --- |
| Feed check | Reads the TV categories of your Indexers. A new release that fits a missing episode, or is a better copy, is judged by the show's Quality Rules. |
| Each night | Several missing episodes of one season get one season search. A single missing episode gets its own search. Unaired episodes are never searched. |
| Always | A copy below **Good enough** keeps looking. A copy in none of the audio languages its Quality Rules want is never good enough, whatever its points. A release in one of them replaces it at the same or a better quality. The release your copy came from, found again on another Indexer or over Usenet instead of torrent, never counts as better. |

## Choices

### Season packs

- A pack is taken only once every episode of the season has aired, or airs within a day. Until then it is turned away with a reason such as "not every episode of season 4 has aired".
- By default a pack is taken only when every episode in it would be new or better. Otherwise the missing episodes are searched one by one. Those episode searches wait behind other work, so a new request or a release ready to download is not held up by a long show.
- When a pack and single episodes are equally good, the pack wins.
- A release with more than one season is turned away unless you allow it.

Change these on **Settings > Searching**, see the settings reference below.

### Shows that take a few episodes at a time

When a show's **Season packs** is set to **Get a few episodes at a time**, HolyArrs searches only the next few missing episodes of a season, one by one. A season pack is taken only when no single-episode release for that episode passes the Quality Rules. HolyArrs then takes just those episodes from the pack. See [Get a season pack a few episodes at a time](downloads.md#get-a-season-pack-a-few-episodes-at-a-time).

- Only qBittorrent can take part of a pack. Usenet and the other Downloaders get the whole season.
- A release with more than one season is always turned away for these shows.
- The **A season pack is taken when** and **Season pack or single episodes** settings do not apply.

### Several Versions

A show kept in HD and 4K is searched once per Version, each with its own Quality Rules. An HD pack fills only HD episodes. The 4K Version needs its own pack.

**Search now** on an episode looks for every Version. **Choose a release** on an episode lists releases for the main Version. A season's list names the Version next to each release.

### Held and Turned down

On **Downloads**, click **Held files** next to the speeds (on a phone, open the **⋯** menu, then **Held files**). **Turned down** is the tab next to **Held**. Each row names the show and episode, like "Copper Valley S01E02".

- **Stop holding** sends the episode back to looking.
- **Take off** allows a turned-down release again.

## If it does not work

**An episode is never searched.**
Cause: **Keep up to date** is off somewhere, or the episode has not aired.
Fix: turn it on for the show, the season, the episode and the Version.

**A season pack is turned away.**
Cause: not every episode has aired, or some episodes already have a copy as good.
Fix: read the reasons in **Choose a release** on the season. To let packs fill only the gaps, change **A season pack is taken when**.

**A season pack is turned away for a show that takes a few episodes at a time.**
Cause: a single-episode release passed, the pack holds several seasons, or qBittorrent could not take it.
Fix: read the reason in **Choose a release** on the episode.

**A release is turned away as early or fake.**
Cause: posted before the last episode it holds aired, or far too small for its length.
Fix: see [Fake and early releases](../movies/search.md#fake-and-early-releases).

For downloads that fail or stall, see [Show downloads](downloads.md).

## For experts

<details class="ha-more"><summary>Settings reference: Settings > Searching</summary>

| Setting | What it does | Default | Change it when |
| --- | --- | --- | --- |
| Search for missing episodes too | The nightly search and **Search all missing** cover aired episodes, a season at a time when several are missing. | On | Your Indexers limit searches. |
| Episode length when not known (minutes) | Used for season pack size checks, 1 to 240. | 20 | Your shows run much longer and packs pass as too small. |
| A season pack is taken when | **Every episode in it would be new or better**, or **At least one episode in it would be new or better**. With the second, the pack fills only the episodes it improves. | Every episode | Packs keep getting turned away. |
| Season pack or single episodes | **Best copy first** (a pack wins a tie), or a season pack whenever one passes the Quality Rules. | Best copy first | You prefer whole seasons. |
| Take Releases with several seasons | Lets a release like seasons 1 to 3 fill every missing episode it holds. | Off | You add old, finished shows. |

Feed check interval and the nightly search count are shared with movies, see [Search for movies settings](../movies/search.md#settings).

</details>

<details class="ha-more"><summary>What a release can hold</summary>

| Kind | Example |
| --- | --- |
| One episode | `Copper.Valley.S01E02.1080p.WEB-DL` |
| Several episodes | `S01E02E03` or `S01E02-E04` |
| A whole season (season pack) | `Copper.Valley.S01.1080p.BluRay` |
| Several seasons | `S01-S03`, `S01 and S02`, `Seasons 1, 2 and 3` |
| An air date, for talk shows and news | `The.Late.Lamp.Show.2025.03.14`. When several episodes aired that day, the episode name, or a part number with no other words (`Part.2`), picks; without one a special gives way, and with two regular episodes you pick it from that episode's own search |
| A running number, for anime | `[Group] Starfall Kitchen - 112 [1080p]` |
| A special | `S00E03`, `S04E00` or `OVA 02` |
| A season named by its name | `Copper.Valley.Rising.01-03` or `Copper Valley Rising` |

HolyArrs searches by the show's name and, on sites that search by words, by a few of its other names. When the show's name differs from its English name, as with anime listed in romaji, the English name is always one of them, since English releases carry it. HolyArrs matches the release to the show by its name or another name the show is known by. It then matches episodes by season and episode, air date or running number. Some shows name their seasons ("Rising" for season 2). HolyArrs then also searches for the show's name followed by the season's name, and reads that name in a release as the season: numbers after it are episodes of that season, and none means the whole season. A name only counts when it follows the show's name straight away and is the name of one of that show's seasons; "Season 2" and "Specials" are not names. Show releases never match movies, and movie releases never match shows. A season pack goes to your Downloader once, as one download.

</details>

## Related

- [Show downloads](downloads.md)
- [Organise shows](organise.md)
- [Search for movies](../movies/search.md)
