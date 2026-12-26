<script lang="ts">
	import { appLocale, t } from '#lib/core/i18n/i18n.svelte.ts';
	import { serverWords } from '#lib/core/i18n/server-words.ts';
	import type { Snippet } from 'svelte';
	import { to } from '#lib/core/paths.ts';
	import { session } from '#lib/core/session.svelte.ts';
	import { bytes } from '#lib/core/format.ts';
	import { libraryEmpty, n, tileWord, type HomeAnswer, type HomeCard } from './home.ts';
	import { sized } from '#lib/core/tmdb-image.ts';
	import { partOff } from '#lib/mediafiles/index.ts';
	import SettingsTile from '#lib/ui/SettingsTile.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import { artGone } from './art-check.ts';
	import { SvelteSet } from 'svelte/reactivity';
	import type { IconName } from '#lib/ui/Icon.svelte';
	import type { Tint } from '#lib/core/settings.ts';
	import { requestStatus } from './request-status.ts';
	import { createHomeOverview } from './home-overview.svelte.ts';
	import { createHomeDisk } from './home-disk.svelte.ts';
	import { createHomeAttention } from './home-attention.svelte.ts';
	import { createHomeDownloads } from './home-downloads.svelte.ts';
	import type { DownloadRow } from '#lib/core/types.ts';
	import type { Health } from '#lib/health/index.ts';
	import HomeSystemBoard from './HomeSystemBoard.svelte';

	type Props = {
		overview: ReturnType<typeof createHomeOverview>;
		disk: ReturnType<typeof createHomeDisk>;
		admin: boolean;
		settled: boolean;
		attentionView: ReturnType<typeof createHomeAttention>;
		uncheckedParts: boolean;
		retrying: boolean;
		retry: () => unknown;
		approver: boolean;
		kid: boolean;
		uncheckedAsks: boolean;
		downloading: ReturnType<typeof createHomeDownloads>;
		fetchingAll: DownloadRow[];
		home: HomeAnswer | null;
		uncheckedDl: boolean;
		now: Date;
		uncheckedHealth: boolean;
		health: Health | null;
		picTile: Snippet<[{ c: HomeCard; label: string }, string, boolean]>;
		tileArt: { pop: string[]; soon: string[]; week: { count: number; posters: string[] }; building: boolean };
	};
	let { overview, disk, admin, settled, attentionView, uncheckedParts, retrying, retry, approver, kid, uncheckedAsks, downloading, fetchingAll, home, uncheckedDl, now, uncheckedHealth, health, picTile, tileArt }: Props = $props();
	// The personal view's Requests tile: each of the person's own open requests with a colour and a plain reason, the ones that need someone first.
	const toneRank = { red: 0, yellow: 1, green: 2 };
	const personalAsks = $derived(
		attentionView.mineShown
			.map((a) => ({ id: a.id, name: a.name, status: requestStatus(a) }))
			.sort((a, b) => toneRank[a.status.tone] - toneRank[b.status.tone])
	);
	// Tile art: a picture that cannot load drops out and the next takes its place; with none left the tile keeps its plain sheet.
	const badArt = new SvelteSet<string>();
	// The Library tile's panels: the first picture Home holds for each kind.
	function libArt(kind: string): string | undefined {
		type Pic = { kind?: string; poster?: string; backdrop?: string; albums?: { cover?: string }[] };
		const cards = Object.values(home ?? {}).flatMap((v) => (Array.isArray(v) ? (v as Pic[]) : []));
		return cards.filter((c) => c?.kind === kind).flatMap((c) => [c.backdrop, c.albums?.[0]?.cover, c.poster]).find((u): u is string => !!u && !badArt.has(u));
	}
	const popArt = $derived(tileArt.pop.find((b) => !badArt.has(b)));
	// The Calendar tile shows what is next in this Library; an empty Library borrows New & Popular's next releases.
	const calArt = $derived.by(() => {
		const own = (home?.soon ?? []).map((c) => c.poster).filter((p): p is string => !!p);
		return (own.length || home?.personal ? own : tileArt.soon).filter((p) => !badArt.has(p)).slice(0, 3);
	});
	// The strip under the pointer names itself where the tile's own words are.
	let calPick = $state<string | null>(null);
	const calNamed = $derived.by(() => {
		const c = (home?.soon ?? []).find((x) => !!x.poster && x.poster === calPick) as { name?: string; kind?: string; at?: string; href?: string } | undefined;
		if (!c?.name) return null;
		const day = c.at ? `${new Intl.DateTimeFormat(appLocale(), { weekday: 'short' }).format(new Date(c.at))} ${new Date(c.at).getDate()}` : '';
		return { href: c.href, name: c.name, sub: [c.kind === 'show' ? t('accounts.account.kind.show') : c.kind === 'movie' ? t('accounts.account.kind.movie') : t('home.music'), day].filter(Boolean).join(' · ') };
	});
	// Coming this week: what lands in this Library from now to seven days on; with nothing of its own, New & Popular's releases this week (never with the personal view on), so the tile is never empty. Both lists already keep to a Kid's limit.
	const week = $derived.by(() => {
		const until = now.getTime() + 7 * 86400000;
		const own = (home?.soon ?? []).filter((c) => c.at && Date.parse(c.at) < until);
		const mine = own.length > 0 || !!home?.personal;
		const posters = mine ? own.map((c) => c.poster).filter((p): p is string => !!p) : tileArt.week.posters;
		// The poster under the pointer turns the tile into a scene from that title.
		const scenes = own
			.filter((c) => c.poster && !badArt.has(c.poster))
			.slice(0, 4)
			.map((c) => ({
				poster: c.poster!,
				art: c.backdrop && !badArt.has(c.backdrop) ? c.backdrop : c.poster!,
				name: c.name,
				href: c.href,
				sub: [new Date(c.at!).toLocaleDateString(appLocale(), { weekday: 'short', month: 'short', day: 'numeric' }), c.kind === 'show' ? t('accounts.account.kind.show') : c.kind === 'movie' ? t('accounts.account.kind.movie') : t('home.music')].join(' · ')
			}));
		return { mine, count: mine ? own.length : tileArt.week.count, posters: posters.filter((p) => !badArt.has(p)).slice(0, 4), scenes };
	});
	const newScenes = $derived.by(() => {
		const out: { cover: string; art: string; name: string; sub: string; href: string }[] = [];
		for (const c of [...overview.recentArrived, ...(home?.new_seasons ?? [])]) {
			const cover = c.kind === 'artist' ? (c.albums?.[0]?.cover ?? c.poster) : c.poster;
			if (!cover || badArt.has(cover) || out.some((x) => x.cover === cover)) continue;
			const day = c.at ? new Date(c.at).toLocaleDateString(appLocale(), { month: 'short', day: 'numeric' }) : '';
			out.push({ href: c.href, cover, art: c.backdrop && !badArt.has(c.backdrop) ? c.backdrop : cover, name: c.name, sub: [serverWords(c.line), day].filter(Boolean).join(' · ') });
			if (out.length === 3) break;
		}
		return out;
	});
	let newPick = $state<string | null>(null);
	const newAt = $derived(Math.max(0, newScenes.findIndex((x) => x.cover === newPick)));
	let weekPick = $state<string | null>(null);
	const weekAt = $derived(Math.max(0, week.scenes.findIndex((x) => x.poster === weekPick)));
	const ago = (at: string) => { const m = Math.max(1, Math.round((now.getTime() - Date.parse(at)) / 60000)); const [v, unit] = m < 60 ? [m, 'minute'] : m < 1440 ? [Math.round(m / 60), 'hour'] : [Math.round(m / 1440), 'day']; return t(`requests.wait.${unit}.${v === 1 ? 'one' : 'other'}`, { n: v }); };
	let diskPick = $state<string | null>(null);
	// Needs attention: the box under the mouse lists its own items; it stays picked until the pointer leaves the tile.
	let urgPick = $state<'fail' | 'wait' | 'note' | null>(null);
	const urgList = $derived(attentionView.fixes.filter((f) => (urgPick === 'note' ? f.tone !== 'fail' && f.tone !== 'wait' : f.tone === urgPick)));
	const urgOn = (k: 'fail' | 'wait' | 'note') => (e: PointerEvent) => {
		void e; void k;
	};
</script>

{#if overview.showOverview}
	<div class="boards" data-testid="home-overview">
		<!-- A tile's head: the same icon square as the Settings pages, its name, and an arrow when it opens a page. -->
		{#snippet head(icon: IconName, tint: Tint, label: string, go = true)}
			<span class="head"><SettingsTile {icon} {tint} /><span class="lab">{label}</span>{#if go}<span class="go" aria-hidden="true"><Icon name="chevronRight" size={16} /></span>{/if}</span>
		{/snippet}
		<!-- A tile whose numbers have not arrived yet. -->
		{#snippet wait(lines = 2)}
			<span class="sk" aria-hidden="true">{#each Array(lines) as _, i (i)}<i></i>{/each}</span><span class="sr-only">{t('home.loading')}</span>
		{/snippet}
		<!-- Disk: what the Library takes, the free room, and a bar along the foot with one part per kind and one for the free room. Pointing at a part puts its size in the number. -->
		{#snippet diskTile(cls: string)}
			{@const free = disk.free?.free}
			{@const kinds = attentionView.libCards.filter((c) => c.size > 0)}
			{@const all = Math.max(1, attentionView.diskTotal + (free ?? 0))}
			{@const picked = kinds.find((c) => c.kind === diskPick)}
			{@const shown = picked ? picked.size : attentionView.diskTotal}
			{@const empty = settled && !picked && free !== undefined && disk.diskState === 'ok' && libraryEmpty(attentionView.libCards)}
			<a class="tile stat {cls}" href={to(admin ? (empty ? '/library/import' : '/settings/library-folders') : '/health')}>
				{@render head('archive', disk.diskTint, t('home.onDisk2'))}
				{#if !settled}
					{@render wait()}
				{:else}
					<span class="num dk-num {picked ? `dk-${picked.kind}` : ''}">{bytes(shown).split(' ')[0]}<small>{bytes(shown).split(' ')[1]}{picked ? ` ${picked.label}` : ''}</small></span>
					<span class="sm dk-sm" class:fail={disk.diskState === 'error'} class:warn={disk.diskState === 'warning'}>{empty ? t(admin ? 'home.noFilesYetImport' : 'home.noFilesYet', { size: bytes(free ?? 0) }) : disk.diskLine}</span>
					{#if kinds.length || free !== undefined}
						<!-- svelte-ignore a11y_no_static_element_interactions -->
						<span class="dk-bar" role="img" aria-label={[...kinds.map((c) => `${c.label} ${bytes(c.size)}`), ...(free !== undefined ? [t('home.free', { size: bytes(free) })] : [])].join(', ')} onpointerleave={() => (diskPick = null)}>
							{#each kinds as c (c.kind)}
								<i class="dk-{c.kind}" style="flex-grow: {(c.size / all) * 100}" title="{c.label} {bytes(c.size)}" onpointerenter={(e) => e.pointerType === 'mouse' && (diskPick = c.kind)}><Icon name={c.icon} /></i>
							{/each}
							{#if free !== undefined}
								<i class="dk-free" class:dk-low={disk.diskState !== 'ok'} style="flex-grow: {(free / all) * 100}" title={t('home.free', { size: bytes(free) })} onpointerenter={() => (diskPick = null)}><Icon name="drive" /></i>
							{/if}
						</span>
					{/if}
				{/if}
			</a>
		{/snippet}
		<!-- Sources or Downloaders: how many work, which have a problem, and one pip each along the foot. -->
		{#snippet partTile(label: string, icon: IconName, tint: Tint, p: { total: number; on: number; working: number; off: number; failing: number }, trouble: string, path: string, empty: string)}
			{@const off = icon === 'source' && partOff('sources')}
			<a class="tile stat" class:lined={settled && !uncheckedParts && !off && p.total > 0} href={to(admin ? (off ? '/settings/parts' : path) : '/health')}>
				{@render head(icon, tint, label)}
				{#if !settled}
					{@render wait()}
				{:else if uncheckedParts}
					<span class="word">{t('home.couldNotRead')}</span>
					<span class="sm">{t('home.homeCouldNotRead')}</span>
				{:else if off}
					<!-- Sources switched off in Parts: no count and no trouble to show. -->
					<span class="word">{t('home.off')}</span>
					<span class="sm">{t('home.sourcesOff')}</span>
				{:else if !p.total}
					<span class="word">{t('home.noneAdded')}</span>
					<span class="sm">{empty}</span>
				{:else}
					{#if icon === 'source'}
					{@const C = 94.25}
					<span class="ring12"><span class="rc"><svg viewBox="0 0 36 36" aria-hidden="true"><circle cx="18" cy="18" r="15" fill="none" stroke="var(--line)" stroke-width="2"/>{#if p.total}<circle cx="18" cy="18" r="15" fill="none" stroke="var(--ok)" stroke-width="2" stroke-linecap="round" stroke-dasharray="{(C * p.working) / p.total} {C}" transform="rotate(-90 18 18)"/>{/if}</svg><b class:warn={p.on > 0 && !p.working}>{n(p.working)}</b></span><span class="tx"><span>{t('home.workingLow')}</span><span>{t('home.ofTotal', { n: n(p.total) })}</span>{#if p.failing}<span class="warn">{t('home.nFailing', { n: n(p.failing) })}</span>{/if}</span></span>
					{:else if icon === 'downloader'}
					<span class="cols3"><span><b>{n(p.working)}</b><i>{t('health.word.working')}</i></span><span><b class:warn={p.failing > 0}>{n(p.failing)}</b><i>{t('home.failing')}</i></span><span class="w"><b>{downloading.speed ? bytes(downloading.speed) + '/s' : '0 B/s'}</b><i>{t('downloads.status.speed')}</i></span></span>
					{#if trouble}<span class="sm warn cols3-msg">{attentionView.partLine(p, trouble)}</span>{/if}
					{:else}
					<span class="num" class:warn={p.on > 0 && !p.working}>{n(p.working)}<small>{t('home.ofWorking', { n: n(p.total) })}</small></span>
					<span class="sm" class:warn={!!trouble}>{attentionView.partLine(p, trouble)}</span>
					<span class="life pips" aria-hidden="true">
						{#if p.total <= 12}
							{#each Array(p.total) as _, i (i)}<i class:bad={i >= p.working && i < p.on} class:off={i >= p.on}></i>{/each}
						{:else}
							{#if p.working}<i style="flex-grow: {p.working}"></i>{/if}{#if p.failing}<i class="bad" style="flex-grow: {p.failing}"></i>{/if}{#if p.off}<i class="off" style="flex-grow: {p.off}"></i>{/if}
						{/if}
					</span>
					{/if}
				{/if}
			</a>
		{/snippet}
		<!-- One count tile. -->
		{#snippet stat(key: string, cls: string)}
			{#if key === 'att' && settled && attentionView.unchecked && !attentionView.fixes.length}
				<button type="button" class="tile stat {cls}" class:busy={retrying} disabled={retrying} onclick={retry} aria-busy={retrying || undefined} data-testid="home-attention">
					{@render head('refresh', 'amber', t('home.needsAttention'), false)}
					<span class="word">{t('home.couldNotCheck')}</span>
					<span class="sm">{t('home.tapToTryAgain')}</span>
				</button>
			{:else if key === 'att'}
				<a class="tile stat att {cls}" href={to(attentionView.fixHref)} onclick={(e) => { if (!e.metaKey && !e.ctrlKey) { e.preventDefault(); overview.board = 'system'; scrollTo({ top: 0 }); } }} data-testid="home-attention" onpointerleave={() => (urgPick = null)}>
					{@render head(attentionView.worst === 'ok' ? 'check' : 'alert', attentionView.attTint, t('home.needsAttention'))}
					{#if !settled}
						{@render wait()}
					{:else if attentionView.fixes.length}
						{@const broken = attentionView.fixes.filter((f) => f.tone === 'fail').length}
						{@const warns = attentionView.fixes.filter((f) => f.tone === 'wait').length}
						<span class="urg" class:open={!!urgPick}>
							<!-- svelte-ignore a11y_no_static_element_interactions -->
							<span onpointerenter={urgOn('fail')} class:sel={urgPick === 'fail'} class:zero={!broken}><b class="fail">{n(broken)}</b><i>{t('health.word.broken')}</i></span>
							<!-- svelte-ignore a11y_no_static_element_interactions -->
							<span onpointerenter={urgOn('wait')} class:sel={urgPick === 'wait'} class:zero={!warns}><b class="warn">{n(warns)}</b><i class="urg-long">{t('home.warnings')}</i><i class="urg-short">{t('home.warnShort')}</i></span>
							<!-- svelte-ignore a11y_no_static_element_interactions -->
							<span onpointerenter={urgOn('note')} class:sel={urgPick === 'note'} class:zero={attentionView.fixes.length === broken + warns}><b>{n(attentionView.fixes.length - broken - warns)}</b><i class="urg-long">{t('home.notices')}</i><i class="urg-short">{t('health.log.info')}</i></span>
						</span>
						<span class="urg-ov">{#each attentionView.fixes.slice(0, attentionView.fixes.length > 9 ? 8 : 9) as f (f.key)}<span><span class="sq" style:background={f.tone === 'fail' ? 'var(--fail)' : 'var(--wait)'}></span><b dir="auto">{f.text}</b>{#if f.since}<em>{ago(f.since)}</em>{/if}</span>{/each}{#if attentionView.fixes.length > 9}<span class="more">{t('home.requestMore', { n: n(attentionView.fixes.length - 8) })}</span>{/if}</span>
					{:else}
						<span class="word">{t('home.allGood')}</span>
						<span class="sm">{t('home.downloadsImportsAndChecks')}</span>
					{/if}
				</a>
			{:else if key === 'ask'}
				{@const approving = approver && !kid && attentionView.waitingCount > 0}
				<a class="tile stat {cls}" href={to('/requests')}>
					{@render head('requests', 'orange', approving ? t('home.toApprove') : attentionView.mineOpen || attentionView.mineDeclined ? t('home.yourAsks') : t('home.requests'))}
					{#if !settled}
						{@render wait()}
					{:else if uncheckedAsks}
						<span class="word">{t('home.couldNotRead')}</span>
						<span class="sm">{t('home.homeCouldNotRead2')}</span>
					{:else if approving && downloading.waitingPics.length}
						{@const first = downloading.waitingPics[0]}
						{#if first}
							{@const more = attentionView.waitingCount - 1}
							{@const who = first.a.asked_by?.name ?? ''}
							<span class="ap">
								<span class="ap-stack" aria-hidden="true">{#each downloading.waitingPics as w (w.a.id + w.pic)}<img src={sized(w.pic, 'poster', 80)} alt="" decoding="async" use:artGone={() => overview.artFailed(w.a, w.pic)} />{/each}</span>
								<span class="ap-x">
									<b>{first.a.name}</b>
									<i>{who}{#if more > 0}<em class="ap-long">{who ? ' · ' : ''}{t('home.moreWaiting', { n: n(more) })}</em><em class="ap-short">{who ? ' ' : ''}+{n(more)}</em>{/if}</i>
									<span class="ap-r" aria-hidden="true"><span class="ap-ok"><Icon name="check" /><em>{t('requests.window.approve')}</em></span><span><Icon name="x" /><em>{t('requests.window.decline')}</em></span></span>
								</span>
							</span>
						{:else}
							<span class="sm">{t(attentionView.waitingCount === 1 ? 'home.askToLookAt' : 'home.asksToLookAt', { n: n(attentionView.waitingCount) })}</span>
						{/if}
					{:else if approving}
						<span class="num">{n(attentionView.waitingCount)}</span>
						<span class="sm">{t(attentionView.waitingCount === 1 ? 'home.askToLookAt2' : 'home.asksToLookAt2')}</span>
					{:else if home?.personal && personalAsks.length}
						<span class="reqs" data-testid="home-request-status">
							{#each personalAsks.slice(0, 2) as r (r.id)}
								<span class="req {r.status.tone}"><i aria-hidden="true"></i><b>{r.name}</b><em title={r.status.reason}>{r.status.reason}</em></span>
							{/each}
							{#if personalAsks.length > 2}<span class="req more">{t('home.requestMore', { n: n(personalAsks.length - 2) })}</span>{/if}
						</span>
					{:else if attentionView.mineOpen}
						<span class="num">{n(attentionView.mineOpen)}</span>
						<span class="sm">{t('home.stillOpen2')}{attentionView.mineDeclined ? ` · ${t('home.turnedDown', { n: n(attentionView.mineDeclined) })}` : ''}</span>
					{:else if attentionView.mineDeclined}
						<span class="num">{n(attentionView.mineDeclined)}</span>
						<span class="sm">{t('home.turnedDown2')}</span>
					{:else}
						<span class="word">{t('home.nothingWaiting')}</span>
						<span class="sm">{approver && !kid ? t('home.noAsksToApprove') : t('home.askForSomethingOn')}</span>
					{/if}
				</a>
			{:else if key === 'lib'}
				<a class="tile stat {cls}" href={to(overview.libHref)} data-testid="home-library">
					{@render head('library', 'indigo', t('home.library'))}
					<span class="pn">
						{#each attentionView.libCards as c (c.kind)}
							{@const art = libArt(c.kind)}
							{@const lost = home?.library?.[c.kind]?.missing ?? 0}
							<span class="pn-{c.kind}">
								{#if art}<img src={sized(art, 'poster', 200)} alt="" decoding="async" use:artGone={() => badArt.add(art)} />{:else}<Icon name={c.icon} />{/if}
								<b>{n(c.big)}</b><i>{c.unit}</i>
								<span class="pn-more">{t('home.sizeOnDisk', { size: bytes(c.size) })}{#if lost}<br />{t('mediafiles.missing.count', { n: n(lost) })}{/if}</span>
							</span>
						{/each}
					</span>
				</a>
			{:else if key === 'disk'}
				{@render diskTile(cls)}
			{:else if key === 'dl'}
				<a class="tile stat {cls}" href={to('/downloads')}>
					{@render head('download', 'blue', t('home.downloads'))}
					<span class="num">{n(fetchingAll.length)}</span>
					<span class="sm">{downloading.stageWords(downloading.countStages(fetchingAll))}</span>
				</a>
			{:else if key === 'soon'}
				<a class="tile stat {cls}" href={to('/calendar')}>
					{@render head('calendar', 'purple', t('home.comingSoon2'))}
					<span class="num">{n(home?.soon?.length ?? 0)}{(home?.soon?.length ?? 0) >= 20 ? '+' : ''}</span>
					<span class="sm">{t('home.inTheNext30')}</span>
				</a>
			{:else if key === 'new'}
				<a class="tile stat scenic new {cls}" class:scened={newScenes.length > 0} href={to(newPick ? newScenes[newAt].href : overview.kindHref(overview.recentArrived[0] ?? home?.new_seasons?.[0]))} data-testid="home-new" onpointerleave={() => (newPick = null)}>
					{#if newScenes.length}
						<span class="scene" aria-hidden="true">
							{#each newScenes as x, i (x.cover)}<img class:on={i === newAt} src={sized(x.art, x.art === x.cover ? 'poster' : 'backdrop', 500)} alt="" decoding="async" use:artGone={() => badArt.add(x.art)} />{/each}
							<span class="scene-info"><b>{newScenes[newAt]?.name}</b><small>{newScenes[newAt]?.sub}</small></span>
						</span>
					{/if}
					{@render head('sparkle', 'pink', t('home.newForYou'))}
					<span class="nw">
						<span class="num">{n(overview.recentNew)}<small><span class="nw-long">{t('home.newTitlesTwoWeeks')}</span><span class="nw-short">{t('home.newTitles')}</span></small></span>
						{#if newScenes.length}<span class="nw-pics" aria-hidden="true">{#each newScenes as x, i (x.cover)}<img class:picked={i === newAt} src={sized(x.cover, 'poster', 160)} alt="" decoding="async" use:artGone={() => badArt.add(x.cover)} onpointerenter={() => (newPick = x.cover)} />{/each}</span>{/if}
					</span>
				</a>
			{:else if key === 'setup'}
				<!-- Before setup: the Library's place says what it needs and opens that step; once only the first title is left, it opens Search. -->
				{@const missing = attentionView.steps.find((s) => !s.done && s.href !== '/search')}
				<a class="tile stat {cls}" href={to(missing?.href ?? '/search')} data-testid="home-setup-library">
					{#if !missing || missing.href === '/settings/library-folders'}{@render head('library', 'indigo', t('home.library'))}{:else}{@render head('download', 'blue', t('home.downloads'))}{/if}
					<span class="word">{missing ? t('home.notSetUpYet') : t('home.addYourFirstTitle')}</span>
					<span class="sm">{missing ? missing.text : t('home.searchForSomethingNew')}</span>
				</a>
			{:else if key === 'explore'}
				<a class="tile stat {cls}" href={to('/explore')}>
					{@render head('compass', 'green', t('home.explore'))}
					<span class="word">{t('home.findSomethingNew')}</span>
					{#if session.can('ask')}<span class="sm">{t('home.pickWhatToAsk')}</span>{/if}
				</a>
			{:else if key === 'popular'}
				<a class="tile stat {cls}" class:art={!!popArt} href={to('/popular')}>
					{#if popArt}<img class="bg" src={sized(popArt, cls === 'big' ? 'large' : 'backdrop')} alt="" decoding="async" use:artGone={() => badArt.add(popArt)} />{/if}
					{@render head('star', 'pink', t('home.newPopular'))}
					<span class="word">{tileWord(tileArt.building, !!popArt, t('home.whatSTrending'))}</span>
					<span class="sm">{t('home.top10sAndComing')}</span>
				</a>
			{:else if key === 'week'}
				<a class="tile stat scenic week {cls}" class:scened={week.scenes.length > 0} href={to(weekPick ? (week.scenes[weekAt]?.href ?? '/calendar') : '/calendar')} data-testid="home-week" onpointerleave={() => (weekPick = null)}>
					{#if week.scenes.length}
						<span class="scene" aria-hidden="true">
							{#each week.scenes as x, i (x.poster)}<img class:on={i === weekAt} src={sized(x.art, x.art === x.poster ? 'poster' : 'backdrop', 500)} alt="" decoding="async" use:artGone={() => badArt.add(x.art)} />{/each}
							<span class="scene-info"><b>{week.scenes[weekAt]?.name}</b><small>{week.scenes[weekAt]?.sub}</small></span>
						</span>
					{/if}
					{@render head('calendar', 'teal', t('home.comingThisWeek'))}
					{#if !settled}
						{@render wait()}
					{:else}
						<span class="wk">
							<span class="num">{n(week.count)}<small>{t('home.thisWeek')}</small></span>
							{#if week.posters.length}<span class="wk-pics" aria-hidden="true">{#each week.posters as p (p)}<img class:picked={week.scenes[weekAt]?.poster === p} src={sized(p, 'poster', 80)} alt="" decoding="async" use:artGone={() => badArt.add(p)} onpointerenter={() => (weekPick = p)} />{/each}</span>{/if}
						</span>
						{#if !week.mine}<span class="sm">{t('home.popularThisWeek')}</span>{/if}
					{/if}
				</a>
			{:else if key === 'calendar'}
				<a class="tile stat {cls}" class:art={calArt.length > 0} href={to(calNamed?.href ?? '/calendar')} onpointerleave={() => (calPick = null)}>
					{#if calArt.length}<span class="bg posters strips" aria-hidden="true">{#each calArt as p (p)}<img src={sized(p, 'poster', 400)} alt="" decoding="async" onpointerenter={(e) => e.pointerType === 'mouse' && (calPick = p)} use:artGone={() => badArt.add(p)} />{/each}</span>{/if}
					{@render head('calendarDay', 'purple', t('home.calendar'))}
					<span class="word cal-word">{calNamed?.name ?? tileWord(tileArt.building, calArt.length > 0, t('home.whatSNext'))}</span>
					<span class="sm">{calNamed?.sub ?? t('home.airDatesAndReleases')}</span>
				</a>
			{:else}
				<a class="tile stat {cls}" href={to('/search')}>
					{@render head('search', 'graphite', t('home.search'))}
					<span class="word">{t('home.lookAnythingUp')}</span>
					<span class="sm">{t('home.byName')}</span>
				</a>
			{/if}
		{/snippet}

		<div class="bento" class:gone={overview.shown !== 'home'} inert={overview.shown !== 'home'} data-testid="home-board">
			{#each overview.places as pl (pl.key)}
				{#if pl.pic}{@render picTile(pl.pic, pl.shape, pl.shape === 'tall')}{:else if pl.stat}{@render stat(pl.stat, pl.shape)}{/if}
			{/each}
		</div>
		{#if overview.showSystem}
			<div class="bento" class:gone={overview.shown !== 'system'} inert={overview.shown !== 'system'} data-testid="home-system">
				<HomeSystemBoard {head} {wait} {diskTile} {admin} {settled} {uncheckedDl} {uncheckedParts} {uncheckedHealth} {retrying} {retry} {downloading} {fetchingAll} {attentionView} {health} {now} active={overview.shown === 'system'} />
			</div>
		{/if}
	</div>
{/if}

<style>
	/* The same sizes as Explore: 279px wide cards at a 1536px window, 5px gaps on wide rows, one 32px rhythm between blocks. The sheet colours live here so the tiles and the Welcome card share them. */
	.home {
		container: home / inline-size; --title-item: max(200px, calc((100vw - 96px) / 5.16)); --poster-item: 168px; --home-gap: 32px; display: flex; flex-direction: column; gap: var(--home-gap); padding-bottom: 48px;
		/* One flat card, as in Settings: the panel colour and a hairline, no gradient or long shadow. */ --sheet-a: var(--surface-1); --sheet-b: var(--surface-1);
		--edge: 0 0 0 1px var(--line);
		--drop: 0 0 #0000;
		--well: light-dark(rgb(20 24 40 / 4%), rgb(255 255 255 / 5%));
		--track: light-dark(rgb(20 24 40 / 9%), rgb(255 255 255 / 12%));
	}

	/* Bento: one grid of tiles. Home has pictures in the roomy places and counts in the small ones; the shape follows how many tiles there are, and every shape fills whole rows. System is the same frame filled with how HolyArrs is running. */
	.boards { position: relative; }
	.boards > .bento { transition: opacity var(--dur) var(--ease-out), translate var(--dur) var(--ease-out); }
	.bento.gone { position: absolute; inset: 0 0 auto; opacity: 0; translate: 0 6px; visibility: hidden; pointer-events: none; transition: opacity var(--dur) var(--ease-out), translate var(--dur) var(--ease-out), visibility 0s linear var(--dur); }
	.bento { display: grid; grid-template-columns: repeat(4, minmax(0, 1fr)); grid-auto-rows: 150px; grid-auto-flow: row dense; gap: 16px; }

	/* The tile is the flat Settings card: the panel colour and a hairline. */
	.tile {
		position: relative; isolation: isolate; min-width: 0; min-height: 0; display: flex; flex-direction: column; padding: 16px 18px; border: 0; border-radius: calc(20px * var(--radius-scale)); overflow: hidden;
		color: var(--text); text-align: start; font: inherit; background: linear-gradient(180deg, var(--sheet-a), var(--sheet-b)); box-shadow: var(--theme-card, var(--edge), var(--drop));
		transition: transform var(--dur) var(--ease-out), box-shadow var(--dur) var(--ease-out), opacity var(--dur-fast) var(--ease-out);
	}
	a.tile, button.tile { cursor: pointer; }
	a.tile:hover, button.tile:hover { box-shadow: 0 0 0 1px var(--line-strong, var(--line)); }
	a.tile:focus-visible, button.tile:focus-visible { outline: none; box-shadow: var(--focus-ring); }
	.tile.busy { opacity: .6; }
	/* The tile sizes sit on the grid, so they also reach the picture tiles, which the page draws and hands in. */
	.bento > :global(.big) { grid-column: span 2; grid-row: span 2; }
	.bento > :global(.tall) { grid-row: span 2; }
	.bento > :global(.wide) { grid-column: span 2; }
	.bento > :global(.banner) { grid-column: 1 / -1; }

	.head { display: flex; align-items: center; gap: 10px; min-width: 0; }
	.lab { flex: 1; min-width: 0; margin: 0; font: 600 14px / 1.3 var(--font-ui); letter-spacing: -0.005em; color: var(--text); overflow: clip visible; text-overflow: ellipsis; white-space: nowrap; }
	.go { flex: none; display: inline-grid; color: var(--text-faint); transition: transform var(--dur) var(--ease-out), color var(--dur-fast) var(--ease-out); }
	a.tile:hover .go { color: var(--text); transform: translateX(2px); }
	.num, .word { margin-top: auto; }
	.num { font: 800 40px / 1 var(--font-display); letter-spacing: -0.04em; font-variant-numeric: tabular-nums; white-space: nowrap; }
	.num small { margin-inline-start: 5px; font: 500 13px / 1 var(--font-ui); letter-spacing: 0; color: var(--text-muted); }
	.word { font: 700 20px / 1.1 var(--font-display); letter-spacing: -0.025em; }
	.sm { margin-top: 5px; font: var(--t-footnote); color: var(--text-muted); overflow: hidden; overflow-wrap: anywhere; display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; }
	.stat > .num + .sm:not(:has(+ .sm)), .stat > .word + .sm:not(:has(+ .sm)) { min-height: 2.6em; }
	/* Two lines that must both show: the row (cut with an ellipsis if long) and "and N more". */
	.sm.two { display: block; }
	.sm.two > span { display: block; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
	.fail, .sm.fail { color: var(--fail); }
	.warn, .sm.warn { color: var(--wait); }
	.sk { margin-top: auto; display: flex; flex-direction: column; gap: 8px; }
	.sk i { display: block; height: 12px; border-radius: var(--r-sm); background: var(--sk-base); }
	.sk i + i { width: 60%; }
	.sk i + i + i { width: 40%; }

	.life { position: absolute; left: 18px; right: 18px; bottom: 6px; display: flex; gap: 2px; height: 4px; border-radius: calc(4px * var(--radius-scale, 1)); overflow: hidden; background: var(--track); }
	.life i { display: block; min-width: 2px; flex-basis: 0; }
	.life.pips { gap: 3px; background: none; }
	.life.pips i { flex: 1; border-radius: calc(4px * var(--radius-scale, 1)); background: var(--ok); }
	.life.pips i.bad { background: var(--wait); }
	.life.pips i.off { background: var(--track); }
	.pic .sm { color: rgb(255 255 255 / 86%); font: 600 12px / 1.3 var(--font-ui); -webkit-line-clamp: 1; line-clamp: 1; }

	/* A count tile with art: the picture fills the sheet and a dark fade from the foot keeps the words white and readable, in both themes. */
	.tile.art { color: #fff; background: #17181d; }
	.tile.art .bg { position: absolute; inset: 0; z-index: -2; width: 100%; height: 100%; object-fit: cover; object-position: center 28%; }
	.tile.art .posters { display: grid; grid-auto-flow: column; grid-auto-columns: 1fr; }
	.tile.art .posters img { width: 100%; height: 100%; min-width: 0; object-fit: cover; }
	.tile.art::after { content: ''; position: absolute; inset: 0; z-index: -1; background: linear-gradient(0deg, rgb(0 0 0 / 85%), rgb(0 0 0 / 45%) 50%, rgb(0 0 0 / 30%)); }
	/* Calendar: the strip you point at opens. */
	.tile.art .strips { display: flex; gap: 1px; }
	.tile.art .strips img { flex: 1 1 0; width: 0; transition: flex-grow .4s var(--ease-out); }
	.tile.art:has(.strips)::after { pointer-events: none; }
	@media (hover: hover) and (pointer: fine) { .tile.art .strips img:hover { flex-grow: 4; } }
	@media (prefers-reduced-motion: reduce) { .tile.art .strips img { transition: none; } }
	.cal-word { white-space: nowrap; overflow: clip visible; text-overflow: ellipsis; max-width: 100%; pointer-events: none; }
	.tile.art .lab, .tile.art .go { color: #fff; }
	.tile.art .sm { color: rgb(255 255 255 / 82%); }

	.reqs { margin-top: auto; display: grid; gap: 5px; min-width: 0; }
	.req { display: grid; grid-template-columns: 8px minmax(0, 1fr); column-gap: 7px; align-items: baseline; min-width: 0; font: var(--t-footnote); }
	.req i { width: 8px; height: 8px; border-radius: 50%; background: var(--text-muted); align-self: center; grid-row: span 2; }
	.req.green i { background: var(--ok); }
	.req.yellow i { background: var(--wait); }
	.req.red i { background: var(--fail); }
	.req b { font-weight: 650; color: var(--text); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
	.req em { font-style: normal; color: var(--text-muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
	.req.more { display: block; color: var(--text-muted); }
	.ask-stack { margin-top: auto; display: flex; align-items: center; }
	.ask-stack img { width: 38px; height: auto; aspect-ratio: 2 / 3; object-fit: cover; border-radius: calc(7px * var(--radius-scale, 1)); margin-inline-start: -12px; background: var(--surface-3); box-shadow: 0 0 0 2.5px var(--sheet-b), 0 6px 14px -4px color-mix(in srgb, var(--shade, #000) 35%, transparent); }
	.ask-stack img:first-child { margin-inline-start: 0; }
	.ask-stack b { min-width: 30px; height: 30px; margin-inline-start: 10px; padding: 0 8px; display: grid; place-items: center; border-radius: var(--r-pill); background: var(--well); box-shadow: inset 0 0 0 1px var(--line); color: var(--text); font: var(--t-footnote); font-weight: 700; font-variant-numeric: tabular-nums; }

	/* To approve: the next request, with the ones behind it peeking out. */
	.ap { margin-top: auto; display: flex; gap: 10px; min-width: 0; }
	.ap-stack { position: relative; flex: none; width: 70px; height: 78px; }
	.ap-stack img { position: absolute; left: 0; top: 0; width: 52px; height: 78px; object-fit: cover; border-radius: var(--r-sm); background: var(--surface-3); box-shadow: 0 0 0 1px var(--line); transform-origin: 50% 100%; transition: transform var(--dur-fast) var(--ease-out), filter var(--dur-fast) var(--ease-out); }
	.ap-stack img:nth-child(1) { z-index: 3; }
	.ap-stack img:nth-child(2) { z-index: 2; transform: translateX(8px) scale(.93); filter: brightness(.65); }
	.ap-stack img:nth-child(3) { z-index: 1; transform: translateX(16px) scale(.86); filter: brightness(.45); }
	@media (hover: hover) and (prefers-reduced-motion: no-preference) {
		.tile:hover .ap-stack img:nth-child(1) { transform: rotate(-4deg); }
		.tile:hover .ap-stack img:nth-child(2) { transform: translateX(6px) rotate(3deg) scale(.93); filter: none; }
		.tile:hover .ap-stack img:nth-child(3) { transform: translateX(11px) rotate(7deg) scale(.88); filter: none; }
	}
	.ap-x { flex: 1; min-width: 0; display: flex; flex-direction: column; justify-content: flex-end; }
	.ap-x b, .ap-x i { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-style: normal; }
	.ap-x b { font-size: 13px; }
	.ap-x i { font-size: 11px; color: var(--text-3); }
	.ap-x em { font-style: normal; }
	.ap-short { display: none; }
	.ap-r { display: flex; gap: 6px; margin-top: 8px; container-type: inline-size; }
	.ap-r > span { flex: 1; min-width: 0; height: 28px; display: flex; align-items: center; justify-content: center; border-radius: var(--r-sm); background: var(--well); font-size: 12px; font-weight: 700; }
	.ap-r > span.ap-ok { background: var(--orange, #f7931e); color: #1b1205; }
	.ap-r :global(svg) { display: none; width: 14px; height: 14px; }
	@container (max-width: 135px) { .ap-r em { display: none; } .ap-r :global(svg) { display: block; } }
	/* Tile icons: two tones of the tile's colour, with no square behind. */
	.head :global(span.tile) { width: 22px; background: none; box-shadow: none; color: var(--tile); }
	.head :global(span.tile svg) { width: 22px; height: 22px; fill: currentColor; fill-opacity: .28; stroke-width: 1.6; }
	/* Needs attention: broken, warnings and notices side by side. */
	.urg { margin-top: auto; display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 4px; }
	.urg > span { display: flex; flex-direction: column; align-items: center; gap: 2px; padding: 8px 8px; border-radius: var(--r-sm); background: var(--well); font-size: 12px; color: var(--text-3); min-width: 0; }
	.urg b { font-size: 26px; line-height: 1; color: var(--text); font-variant-numeric: tabular-nums; }
	.urg b.fail { color: var(--red); }
	.urg b.warn { color: var(--amber); }
	/* A longer word in another language ends in dots, never over its neighbour. */
	.urg i, .cols3 i, .ap-r em { max-width: 100%; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
	.urg i { font-style: normal; }
	.urg .zero { opacity: .45; }
	.tile.att { padding-inline: 10px; }
	@media (max-width: 767px) { .tile.att { padding-inline: 6px; } }
	.urg { container-type: inline-size; }
	@container (max-width: 215px) { .urg > span { font-size: 11px; } .urg .urg-long { display: none; } .urg .urg-short { display: inline; } }
	@container (max-width: 160px) { .tile .urg > span { font-size: 10px; } }
	.urg-short { display: none; }

	.ring12 { display: flex; align-items: center; gap: 14px; margin-top: auto; min-width: 0; }
	.ring12 .rc { position: relative; flex: none; width: 64px; height: 64px; display: grid; place-items: center; }
	.ring12 svg { position: absolute; inset: 0; width: 100%; height: 100%; }
	.ring12 .rc b { font-size: 22px; font-weight: 600; font-variant-numeric: tabular-nums; }
	.ring12 .rc b.warn { color: var(--wait); }
	.ring12 .tx { display: flex; flex-direction: column; gap: 2px; min-width: 0; font-size: 12px; line-height: 16px; }
	.ring12 .tx > span { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; color: var(--text-2); }
	.ring12 .tx > .warn { color: var(--wait); }
	@media (max-width: 767px) { .ring12 .rc { width: 56px; height: 56px; } .ring12 .rc b { font-size: 18px; } .ring12 { gap: 10px; } }
	.cols3 > span + span { border-inline-start-color: color-mix(in srgb, var(--text) 12%, transparent); }

	.cols3 { display: flex; margin-top: auto; }
	.cols3 > span { flex: 1; display: flex; flex-direction: column; gap: 1px; min-width: 0; }
	.cols3 > span + span { border-inline-start: 1px solid var(--line); padding-inline-start: 10px; }
	.cols3 > .w { flex: 1.3; }
	.cols3 b { font-size: 22px; line-height: 26px; font-weight: 700; white-space: nowrap; font-variant-numeric: tabular-nums; }
	.cols3 b.warn { color: var(--wait); }
	.cols3 .w b { font-size: 17px; }
	.cols3 i { font-style: normal; font-size: 11px; line-height: 15px; color: var(--text-3); }
	.cols3-msg { margin-top: 6px; display: -webkit-box; -webkit-box-orient: vertical; -webkit-line-clamp: 2; line-clamp: 2; overflow: hidden; }

	.tile.att .urg { flex: 1; margin-top: 12px; }
	.tile.att .urg > span { justify-content: center; }
	.tile.att { position: relative; overflow: hidden; }
	.urg-ov { display: none; }
	.tile.att.tall .urg-ov { display: none; flex-direction: column; gap: 3px; margin-top: 14px; font-size: 12px; line-height: 16px; min-height: 0; overflow: hidden; }
	.urg-ov > span { display: flex; align-items: center; gap: 7px; min-width: 0; white-space: nowrap; }
	.urg-ov .sq { display: block; flex: none; width: 5px; height: 5px; border-radius: 1px; }
	.urg-ov b { flex: 1 1 auto; min-width: 0; overflow: hidden; text-overflow: ellipsis; font-weight: 400; }
	.urg-ov em { flex: none; margin-inline-start: auto; padding-inline-start: 8px; font-style: normal; color: var(--text-3); font-size: 11px; }
	.urg-ov .more { color: var(--text-3); font-size: 11px; padding-inline-start: 12px; }
	.tile.att.tall .urg { margin-top: 14px; }
	.urg > span { transition: background .2s var(--ease-out); }
	.urg.open { margin-top: 8px; }
	.urg.open > span { flex-direction: row; justify-content: center; align-items: baseline; gap: 5px; padding: 3px 2px; font-size: 11px; }
	.urg.open b { font-size: 13px; }
	.urg.open > .sel { opacity: 1; box-shadow: inset 0 0 0 1px color-mix(in srgb, var(--text) 30%, transparent); }
	.urg-list { display: flex; flex-direction: column; margin-top: 6px; min-height: 0; overflow: hidden; font-size: 12px; line-height: 1.45; }
	.urg-list > span { flex: none; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
	.urg-list .none { color: var(--text-3); }
	.urg-list { gap: 3px; margin-top: 10px; line-height: 1.3; }
	.urg-list b { font-weight: 600; }
	.urg-list em { font-style: normal; color: var(--text-3); }
	.urg-list .none { font-size: 11px; }
	.urg.open { display: none; }
	.urg-list { margin-top: 10px; gap: 3px; font-size: 12px; line-height: 15px; }
	.urg.open > span { height: 22px; padding: 0 4px; border-radius: 6px; }
	.urg.open b, .urg.open i { font-size: 11px; line-height: 1; }
	.urg-list { margin-top: 10px; gap: 6px; font-size: 12px; line-height: 16px; }
	.urg-list > span { display: flex; align-items: center; gap: 7px; min-width: 0; }
	.urg-list b { flex: 0 1 auto; min-width: 0; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
	.urg-list em { flex: 1; min-width: 0; overflow: hidden; text-overflow: ellipsis; text-align: end; font-size: 11px; }
	.urg-list em { margin-inline-start: auto; flex: none; }
	.urg-list .dot { flex: none; width: 6px; height: 6px; border-radius: 50%; }
	.urg-list .dot.wait { background: var(--amber); }
	.urg-list .dot.fail { background: var(--red); }
	.urg-list .none { padding-inline-start: 13px; }
	.urg.open .urg-long { display: none; }
	.urg.open .urg-short { display: inline; }
	.urg-list { margin-top: 8px; gap: 4px; }
	.urg.open > span { align-items: center; gap: 4px; padding: 5px 4px; }
	.urg.open b { font-size: 12px; line-height: 1; }
	/* Library: one picture panel per kind with its count. */
	.pn { margin-top: auto; display: grid; grid-auto-flow: column; grid-auto-columns: 1fr; gap: 6px; height: 74px; }
	.pn > span { position: relative; display: flex; flex-direction: column; justify-content: flex-end; align-items: center; padding-bottom: 6px; border-radius: var(--r-sm); overflow: hidden; background: var(--well); min-width: 0; isolation: isolate; }
	.pn img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; z-index: -2; }
	.pn img + b { text-shadow: 0 1px 4px #000; }
	.pn > span:has(img)::after { content: ''; position: absolute; inset: 0; z-index: -1; background: linear-gradient(to top, rgba(0,0,0,.85), rgba(0,0,0,.2)); }
	.pn > span:has(img) { color: #fff; }
	.pn-more { display: none; font-size: 11px; line-height: 1.35; opacity: .9; white-space: nowrap; }
	@media (hover: hover) and (pointer: fine) {
		.pn { display: flex; }
		.pn > span { flex: 1 1 0; min-width: 0; transition: flex-grow .35s var(--ease-out); }
		.pn:has(> span:hover) > span:hover { flex-grow: 5; align-items: flex-start; padding-inline: 9px; }
		.pn:has(> span:hover) > span:hover b { display: inline; }
		.pn:has(> span:hover) > span:hover .pn-more { display: block; } .pn:has(> span:hover) > span:hover { display: block; align-content: end; padding: 0 10px 8px; } .pn:has(> span:hover) > span:hover i { margin-inline-start: 5px; } .pn:has(> span:hover) > span:hover b { font-size: 20px; line-height: 1; } .pn:has(> span:hover) > span:hover i { font-size: 12px; font-weight: 600; } .pn > span:hover .pn-more { margin-top: 3px; font-size: 11px; line-height: 1.4; font-weight: 500; opacity: .75; text-shadow: 0 1px 3px #000; } .pn > span:hover::after { background: linear-gradient(to top, rgba(0,0,0,.9) 20%, rgba(0,0,0,.25)); }
		.pn:has(> span:hover) > span:not(:hover) :is(b, i) { visibility: hidden; }
	}
	.pn b { font-size: 22px; line-height: 1.1; font-variant-numeric: tabular-nums; }
	.pn i { font-style: normal; font-size: 11px; opacity: .85; }
	/* New for you: the count, and up to three covers stacked like sleeves beside it. */
	.nw { container-type: inline-size; margin-top: auto; display: flex; align-items: flex-end; justify-content: space-between; gap: 8px; min-width: 0; }
	.nw .num { margin-top: 0; flex: none; display: flex; flex-direction: column; gap: 4px; }
	.nw .num small { margin-inline-start: 0; }
	.nw-short { display: none; }
	/* Beside the covers there is only room for the long line in a wide tile. */
	@container (max-width: 215px) { .nw-long { display: none; } .nw-short { display: inline; } }
	.nw-pics { flex: none; display: flex; padding: 0 8px 6px 4px; }
	.nw-pics img { width: 58px; height: 58px; object-fit: cover; border-radius: var(--r-sm); margin-inline-start: -41px; background: var(--surface-3); box-shadow: 0 0 0 1px var(--line), 0 3px 10px color-mix(in srgb, var(--shade, #000) 45%, transparent); transition: transform var(--dur-fast) var(--ease-out); }
	.nw-pics img:first-child { margin-inline-start: 0; transform: rotate(-12deg); }
	.nw-pics img:nth-child(2) { transform: translateY(-5px); }
	.nw-pics img:nth-child(3) { transform: rotate(10deg); }
	@media (hover: hover) and (prefers-reduced-motion: no-preference) { .tile:hover .nw-pics img:first-child { transform: rotate(-16deg); } .tile:hover .nw-pics img:nth-child(3) { transform: rotate(14deg); } }
	/* Coming this week: the count, and up to four posters fanned like cards beside it. */
	.tile.scenic { position: relative; overflow: hidden; isolation: isolate; }
	.scene { display: none; }
	@media (hover: hover) and (pointer: fine) {
		.scene { display: block; position: absolute; inset: 0; z-index: -1; opacity: 0; transition: opacity .3s var(--ease-out); pointer-events: none; }
		.scene img { position: absolute; inset: 0; width: 100%; height: 100%; object-fit: cover; opacity: 0; transition: opacity .45s var(--ease-out); }
		.scene img.on { opacity: 1; }
		.scene::after { content: ''; position: absolute; inset: 0; background: linear-gradient(rgb(0 0 0 / .75), rgb(0 0 0 / .4) 50%, rgb(0 0 0 / .8)); }
		.scene-info { position: absolute; z-index: 1; inset-inline: 17px; top: 46px; display: flex; flex-direction: column; color: #fff; text-shadow: 0 1px 4px #000; }
		.scene-info b, .scene-info small { white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
		.scene-info small { opacity: .85; }
		.tile.scened:hover .scene { opacity: 1; }
		.tile.scened:hover :global(.head) { color: #fff; }
		.tile.scened:hover .num { visibility: hidden; }
		.tile.scened:hover .wk-pics, .tile.scened:hover .nw-pics { zoom: .7; }
		.tile.scened:hover .wk, .tile.scened:hover .nw { justify-content: flex-end; }
		.tile.scened:hover .wk-pics img:not(.picked), .tile.scened:hover .nw-pics img:not(.picked) { filter: brightness(.5); }
	}
	.wk { margin-top: auto; display: flex; align-items: flex-end; justify-content: space-between; gap: 8px; min-width: 0; }
	.wk .num { margin-top: 0; flex: none; display: flex; flex-direction: column; gap: 4px; overflow: hidden; }
	.wk .num small { margin-inline-start: 0; }
	.wk-pics { flex: none; display: flex; padding: 0 6px 4px 0; }
	.wk-pics img { width: 46px; height: 69px; object-fit: cover; border-radius: var(--r-sm); margin-inline-start: -20px; background: var(--surface-3); box-shadow: 0 0 0 1px var(--line), -4px 0 10px -2px color-mix(in srgb, var(--shade, #000) 45%, transparent); transform-origin: 50% 100%; transform: rotate(var(--turn, 0deg)); transition: transform var(--dur-fast) var(--ease-out); }
	.wk-pics img:first-child { margin-inline-start: 0; --turn: -7deg; }
	.wk-pics img:nth-child(2) { --turn: -2deg; }
	.wk-pics img:nth-child(3) { --turn: 3deg; }
	.wk-pics img:nth-child(4) { --turn: 8deg; }
	@media (hover: hover) and (prefers-reduced-motion: no-preference) { .tile:hover .wk-pics img { transform: translateY(-4px) rotate(var(--turn, 0deg)); } }

	/* Dark theme's red and amber are light colours, so the digits go dark there to stay readable. */
	.more:focus-visible { outline: none; box-shadow: var(--focus-ring); }
	.more { position: relative; margin-top: auto; align-self: flex-start; display: inline-flex; align-items: center; gap: 2px; min-height: 28px; border-radius: calc(8px * var(--radius-scale, 1)); color: var(--accent-text); font: 600 13px / 1 var(--font-ui); }
	.more::after { content: ''; position: absolute; inset: -8px 0; }
	.more:hover { text-decoration: underline; text-underline-offset: 3px; }
	.rest-ok { margin-top: auto; display: flex; align-items: center; gap: 8px; font: var(--t-footnote); color: var(--text-muted); }

	/* Two columns (a narrow window, a tablet, a phone): the big tiles keep their two-by-two, the tall one becomes one row, an odd last tile spans the row, and everything inside a tile takes its compact size (the rows are 132px here). */
	/* Four columns on a narrow area: smaller titles, so every tile name stays on one line. */
	@container home (min-width: 761px) and (max-width: 1000px) {
		.tile { padding-inline: 14px; }
		.head { gap: 8px; }
		.lab { font-size: 13px; }
		.word { font-size: 16px; white-space: nowrap; overflow: clip visible; text-overflow: ellipsis; }
		.num { font-size: 32px; }
	}
	@container home (max-width: 760px) {
		.bento { grid-template-columns: repeat(2, minmax(0, 1fr)); grid-auto-rows: 132px; gap: 10px; }
		.bento > :global(.tall) { grid-row: span 1; }
		.bento > :global(.fill) { grid-column: span 2; }
		/* The Calendar keeps its two rows here too; the eight-tile shape leaves room for it. */
		.bento > :global(.tall.keep) { grid-row: span 2; }
		.tile { padding: 12px 14px; border-radius: calc(18px * var(--radius-scale)); }
		.head { gap: 8px; }
		.lab { font-size: 13px; }
		.num { font-size: 30px; }
		.num small { font-size: 12px; margin-inline-start: 4px; }
		.word { font-size: 17px; }
		.life { left: 14px; right: 14px; bottom: 5px; height: 3px; }
		.sm { line-height: 1.3; }
		.ask-stack img { width: 32px; margin-inline-start: -10px; border-radius: var(--r-sm); }
		.ask-stack b { min-width: 26px; height: 26px; margin-inline-start: 8px; }
		.ap { gap: 6px; }
		.ap-stack { width: 50px; height: 66px; }
		.ap-stack img { width: 38px; height: 66px; }
		.ap-stack img:nth-child(2) { transform: translateX(6px) scale(.93); }
		.ap-stack img:nth-child(3) { transform: translateX(12px) scale(.86); }
		.ap-long { display: none; }
		.ap-short { display: inline; }
		.urg b { font-size: 20px; }
		.urg > span { padding: 6px 8px; font-size: 11px; }
		.urg-long { display: none; }
		.urg-short { display: inline; }
		.pn { height: 62px; gap: 4px; }
		.pn b { font-size: 18px; }
		.pn i { font-size: 10px; }
		.nw-long { display: none; }
		.nw-short { display: inline; }
		.nw-pics img { width: 42px; height: 42px; margin-inline-start: -31px; }
		.nw-pics img:first-child { margin-inline-start: 0; }
		.wk-pics img { width: 32px; height: 48px; margin-inline-start: -19px; }
		.wk-pics img:first-child { margin-inline-start: 0; }
}
	/* Phones: the big tiles have less room, so two downloads show and the problem rows keep only their arrow. */
	@container home (max-width: 560px) {
		/* The Downloading tile takes the height its rows need instead of two fixed rows (it left ~90px empty on a phone). */
		.bento { grid-auto-rows: minmax(132px, auto); }
		/* Long words (Hungarian and others): tile names and step names wrap to a second line instead of ending in "...", and every value box is two lines tall and sits right under the name, so the values in a row start on one line whether their word wraps or not. */
		.lab { white-space: normal; overflow: visible; text-overflow: clip; overflow-wrap: break-word; hyphens: auto; }
		.stat:not(.dl, .big, .tall) > .num, .stat:not(.dl, .big, .tall) > .word { min-height: 38px; margin-top: 6px; }
}
	/* Two columns on a wide screen: a little taller, so pictures are not thin strips. */
	@container home (min-width: 560px) and (max-width: 760px) {
		.bento { grid-auto-rows: 150px; }
}
	/* Phones: smaller request posters, so a two-line note under them stays inside the tile in long languages. */
	@container home (max-width: 400px) {
		.ask-stack img { width: 28px; margin-inline-start: -9px; }
		.ask-stack img:first-child { margin-inline-start: 0; }
		.ask-stack b { min-width: 24px; height: 24px; margin-inline-start: 6px; }
}
	/* Phones: a tile's small line stays on one line, so the two tiles side by side line up. */
	@container home (max-width: 760px) {
		.sm { display: block; white-space: nowrap; overflow: clip visible; text-overflow: ellipsis; }
	}
	/* A small phone (360): the tile names still fit. */
	@container home (max-width: 340px) {
		.tile { padding-inline: 12px; }
		.life { left: 12px; right: 12px; }
		.head { gap: 7px; }
		.lab { font-size: 12.5px; letter-spacing: -0.012em; }
}
	/* Phones: Search and Explore become two round buttons beside the switch; the note goes under them and keeps its line when there is a switch, so Home and System start at the same height. */
	@media (max-width: 767px) {
		.home { --home-gap: 26px; --poster-item: 54vw; --title-item: calc((100cqi - var(--shelf-gap)) / 1.6 / .78); }
		.go { display: none; }
}
	/* An odd last line takes the whole width, so the sheet has no empty half. */
	.up-th img { width: 100%; height: 100%; object-fit: cover; object-position: center 28%; }
	.up-t b { font: 600 14px / 1.3 var(--font-ui); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
	.up-t span { font: var(--t-footnote); color: var(--text-muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
	@container home (max-width: 700px) {
}
	.segs i { height: 4px; border-radius: calc(2px * var(--radius-scale, 1)); background: var(--track); }
	.steps a { display: flex; align-items: center; gap: 12px; min-height: 48px; padding: 0 10px; border-radius: var(--r-btn); color: var(--text); font: var(--t-callout); font-weight: 500; }
	.steps a:hover { background: var(--well); }
	.steps a:focus-visible { outline: none; box-shadow: var(--focus-ring); }
	.steps a > :global(.icon) { color: var(--text-muted); }
	.steps .done a { color: var(--text-muted); }

	/* High Contrast (forced colors) drops shadows and fills: tiles, the steps box and the ticks get a system border, focus gets a system outline, and the small coloured marks (dots, pips, the foot line, the count) keep their colours. */
	@media (forced-colors: active) {
		.home :global(:focus-visible) { outline: 2px solid Highlight !important; outline-offset: 2px; }
		.tile { border: 1px solid CanvasText; }
		.life, .ask-stack b { forced-color-adjust: none; }
		.life:not(.pips), .life.pips i.off { outline: 1px solid CanvasText; outline-offset: -1px; }
}
	.dk-bar { display: flex; gap: 2px; width: 100%; height: 22px; flex: none; margin-top: 2px; }
	.tile.stat > .num.dk-num { margin-top: auto; padding-top: 8px; }
	/* Taller lines (Odia, Hindi) take their room from the gap above, so the bar stays inside the tile. */
	.stat > .num + .sm.dk-sm { min-height: 0; flex: none; padding-top: 1px; margin-top: calc(4px - 2 * (1lh - 1.3em)); margin-bottom: 4px; }
	.dk-bar i { flex: 1 1 0; min-width: 24px; display: flex; align-items: center; justify-content: center; border-radius: calc(4px * var(--radius-scale, 1)); color: #0b1416; }
	.dk-bar i:first-child { border-start-start-radius: calc(8px * var(--radius-scale, 1)); border-end-start-radius: calc(8px * var(--radius-scale, 1)); }
	.dk-bar i:last-child { border-start-end-radius: calc(8px * var(--radius-scale, 1)); border-end-end-radius: calc(8px * var(--radius-scale, 1)); }
	@media (hover: hover) { .dk-bar i:hover { filter: brightness(1.18); } }
	.dk-bar :global(svg) { width: 14px; height: 14px; }
	.dk-bar .dk-movie { background: #1ea9be; }
	.dk-bar .dk-show { background: #a78bfa; }
	.dk-bar .dk-artist { background: #f59e0b; }
	.dk-bar .dk-free { background: var(--line-strong, var(--line)); color: var(--text); }
	.dk-bar .dk-free.dk-low { background: #b91c1c; color: #fff; }
	/* The number takes the pointed part's colour, mixed with the text colour so it reads on light and dark. */
	.num.dk-movie { color: color-mix(in srgb, #1ea9be 75%, var(--text)); }
	.num.dk-show { color: color-mix(in srgb, #8b6cf0 80%, var(--text)); }
	.num.dk-artist { color: color-mix(in srgb, #f59e0b 65%, var(--text)); }
	@media (forced-colors: active) { .dk-bar i { border: 1px solid CanvasText; } }
</style>
