<script lang="ts">
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import type { Snippet } from 'svelte';
	import { onMount } from 'svelte';
	import { to } from '#lib/core/paths.ts';
	import { bytes, percent, agoLong, duration } from '#lib/core/format.ts';
	import { n, uncheckedLine } from './home.ts';
	import { stageOf } from '#lib/downloads/index.ts';
	import { partOff } from '#lib/mediafiles/index.ts';
	import { metadataOutage } from '#lib/metadata/index.ts';
	import SettingsTile from '#lib/ui/SettingsTile.svelte';
	import Icon from '#lib/ui/Icon.svelte';
	import Button from '#lib/ui/Button.svelte';
	import type { IconName } from '#lib/ui/Icon.svelte';
	import type { Tint } from '#lib/core/settings.ts';
	import type { DownloadRow, EventPage } from '#lib/core/types.ts';
	import { api } from '#lib/core/api.ts';
	import type { Health } from '#lib/health/index.ts';
	import type { createHomeAttention } from './home-attention.svelte.ts';
	import type { createHomeDownloads } from './home-downloads.svelte.ts';

	// The System board: how HolyArrs is running. It fills the same grid as Home, so the tiles are the grid's own children.
	type Props = {
		head: Snippet<[IconName, Tint, string, boolean?]>;
		wait: Snippet<[number?]>;
		diskTile: Snippet<[string]>;
		admin: boolean;
		settled: boolean;
		uncheckedDl: boolean;
		uncheckedParts: boolean;
		uncheckedHealth: boolean;
		retrying: boolean;
		retry: () => unknown;
		downloading: ReturnType<typeof createHomeDownloads>;
		fetchingAll: DownloadRow[];
		attentionView: ReturnType<typeof createHomeAttention>;
		health: Health | null;
		now: Date;
		/** System is on screen; the counts refresh only then. */
		active: boolean;
	};
	let { head, wait, diskTile, admin, settled, uncheckedDl, uncheckedParts, uncheckedHealth, retrying, retry, downloading, fetchingAll, attentionView, health, now, active }: Props = $props();

	// Today's work: grabs, imports and failures since local midnight, counted from the History events.
	let today = $state<{ grabbed: number; imported: number; failed: number } | null>(null);
	let readAt = 0;
	async function loadToday() {
		readAt = Date.now();
		const from = new Date(); from.setHours(0, 0, 0, 0);
		const count = async (kinds: string) => (await api.get<EventPage>('/events?' + new URLSearchParams({ kind: kinds, from: from.toISOString(), limit: '1' }))).total;
		try {
			const [grabbed, imported, failed] = await Promise.all([
				count('download_sent'),
				count('import_done,import_partly_done,file_replaced'),
				count('download_failed,download_vanished,import_failed,import_rejected,file_hold_failed')
			]);
			today = { grabbed, imported, failed };
		} catch { today = null; }
	}
	// Read once when Home goes quiet, so System opens with its numbers and Home's first paint is not slowed.
	onMount(() => {
		if (!('requestIdleCallback' in window)) { const id = setTimeout(loadToday, 1000); return () => clearTimeout(id); }
		const id = requestIdleCallback(() => void loadToday(), { timeout: 3000 });
		return () => cancelIdleCallback(id);
	});
	// While System is shown: catch up if the numbers are a minute old, then every minute. Hidden, it asks nothing.
	$effect(() => {
		if (!active) return;
		if (readAt && Date.now() - readAt >= 60000) void loadToday();
		const id = setInterval(loadToday, 60000);
		return () => clearInterval(id);
	});
</script>

	<a class="tile stat big dl" href={to('/downloads')}>
		{@render head('download', 'blue', t('home.downloading4'))}
		{#if !settled}
			{@render wait(3)}
		{:else if uncheckedDl}
			<span class="word">{t('home.couldNotRead')}</span>
			<span class="sm">{t('home.homeCouldNotRead3')}</span>
		{:else}
			{#if downloading.speed}
				<span class="num">{bytes(downloading.speed).split(' ')[0]}<small>{bytes(downloading.speed).split(' ')[1]}/s</small></span>
			{:else}
				<span class="num">{n(downloading.dlCount.down)}<small>{t('home.downloading')}</small></span>
			{/if}
			<!-- The three steps a download goes through, in order. -->
			<ol class="flow" aria-label={t('home.downloadsByStep')}>
				<li><b>{n(downloading.dlCount.waiting)}</b><span>{t('home.waiting3')}</span></li>
				<li><b>{n(downloading.dlCount.down)}</b><span>{t('home.downloading4')}</span></li>
				<li><b>{n(downloading.dlCount.imp)}</b><span>{t('home.importing2')}</span></li>
			</ol>
			{#if fetchingAll.length}
				<ul class="dl-list">
					{#each downloading.dlList as d (d.live_key ?? d.id)}
						{@const moving = ['downloading', 'stalled'].includes(stageOf(d))}
						<li><b dir="auto">{d.title || d.name}</b><span>{downloading.dlState(d)}</span>{#if moving}<i class="pb"><i style="width: {percent(d.progress)}%"></i></i>{/if}</li>
					{/each}
				</ul>
			{:else if downloading.recentDone.length}
				<ul class="dl-list done">
					{#each downloading.recentDone as d (d.id)}
						<li><b dir="auto">{d.title || d.name}</b><span>{t('home.finished', { when: agoLong(d.finished_at, now.getTime()) })}</span></li>
					{/each}
				</ul>
			{:else}
				<span class="quiet">{downloading.notSent ? t('home.notSentByHolyArrs', { n: n(downloading.notSent) }) : ''}{downloading.pausedCount ? ' ' + t('home.paused2', { n: n(downloading.pausedCount) }) : ''}</span>
			{/if}
		{/if}
	</a>
	<section class="tile stat big att" aria-labelledby="h-fix" data-testid="home-problems">
		<header class="head">
			<SettingsTile icon={attentionView.worst === 'ok' ? 'check' : 'alert'} tint={attentionView.attTint} />
			<h2 class="lab" id="h-fix">{t('home.needsAttention')}</h2>
			{#if attentionView.fixes.length}<b class="count {attentionView.worst}">{n(attentionView.fixes.length)}</b>{/if}
		</header>
		{#if !settled}
			{@render wait(3)}
		{:else if attentionView.fixes.length}
			<ul class="fixes">
				{#each attentionView.fixShown as g (g.key)}
					<li>
						<a class="fix" href={to(g.href)}>
							<i class="tone {g.tone}" aria-hidden="true"></i>
							<span class="ft"><span class="sr-only">{g.word}: </span><b dir="auto">{g.title}</b><span dir="auto">{g.reason}</span></span>
							<span class="fa"><span class="act">{g.action}</span><Icon name="chevronRight" size={14} /></span>
						</a>
					</li>
				{/each}
			</ul>
			{#if attentionView.fixHidden}
				<a class="more" href={to(attentionView.fixHidden.href)}>{attentionView.fixHidden.text}<Icon name="chevronRight" size={13} /></a>
			{:else if attentionView.unchecked}
				<span class="rest-ok">{t('home.someChecksCouldNot')}</span>
			{:else if attentionView.fixShown.length <= 2 && attentionView.passedCount}
				<span class="rest-ok"><i class="tone ok" aria-hidden="true"></i>{t(attentionView.passedCount === 1 ? 'home.otherCheckPassed' : 'home.otherChecksPassed', { n: n(attentionView.passedCount) })}</span>
			{/if}
		{:else if attentionView.unchecked}
			<span class="word">{t('home.couldNotCheck')}</span>
			<span class="sm">{uncheckedLine(uncheckedDl, uncheckedHealth || uncheckedParts)}</span>
			<span class="again"><Button size="sm" variant="secondary" busy={retrying} onclick={retry}>{t('home.tryAgain')}</Button></span>
		{:else}
			<!-- All good: what was checked, each with its tick. -->
			{#if attentionView.passed.length}
				<ul class="passed">
					{#each attentionView.passed.slice(0, 8) as w (w)}<li><Icon name="check" size={14} />{w}</li>{/each}
				</ul>
			{/if}
			<span class="word">{t('home.allGood')}</span>
			<span class="sm">{t('home.downloadsImportsAndChecks2')}</span>
		{/if}
	</section>
	{@render diskTile('')}
	<a class="tile stat" href={to(admin ? '/downloads/history' : '/health')}>
		{@render head('list', 'orange', t('discover.calendar.today'))}
		{#if !today}
			{@render wait()}
		{:else}
			<span class="sm p7s">{t('home.grabbedToday', { n: n(today.grabbed) })}</span>
			<span class="p7"><span><b>{n(today.imported)}</b><i>{t('home.importedLow')}</i></span><span><b class:bad={today.failed > 0}>{n(today.failed)}</b><i>{t('home.failedLow')}</i></span></span>
		{/if}
	</a>
	<a class="tile stat" href={to(admin ? (partOff('sources') ? '/settings/parts' : '/settings/sources') : '/health')}>
		{@render head('source', 'purple', t('home.sources'))}
		{#if !settled}
			{@render wait()}
		{:else if uncheckedParts}
			<span class="word">{t('home.couldNotRead')}</span>
		{:else if partOff('sources')}
			<span class="word">{t('home.off')}</span>
			<span class="sm">{t('home.sourcesOff')}</span>
		{:else if !attentionView.srcs.total}
			<span class="word">{t('home.noneAdded')}</span>
			<span class="sm">{t('home.addASourceTo')}</span>
		{:else}
			{@const p = attentionView.srcs}
			<span class="sm p7s">{t(p.total === 1 ? 'home.nIndexer' : 'welcome.choose.nIndexers', { n: n(p.total) })}</span>
			<span class="p7"><span><b class:warn={p.on > 0 && !p.working}>{n(p.working)}</b><i>{t('home.workingLow')}</i></span><span><b class:warn={p.failing > 0}>{n(p.failing)}</b><i>{t('home.failingLow')}</i></span></span>
		{/if}
	</a>
	<a class="tile stat run18" href={to('/health')}>
		{@render head('clock', 'graphite', t('home.runningFor'))}
		{#if !settled}
			{@render wait()}
		{:else}
			{#if health && !uncheckedParts}<span class="num">{duration(health.uptime_s)}</span>{:else}<span class="word">{t('home.couldNotRead')}</span>{/if}
			{#if health && !uncheckedParts}<span class="sm">{t('home.version', { version: health.version })}</span>{/if}
			<span class="sm meta"><i class="tone" class:ok={!metadataOutage.s.down} class:wait={metadataOutage.s.down} aria-hidden="true"></i>{metadataOutage.s.down ? t('home.metadataServerDown') : t('home.metadataServerOnline')}</span>
		{/if}
	</a>

<style>
	.tile {
		position: relative; isolation: isolate; min-width: 0; min-height: 0; display: flex; flex-direction: column; padding: 16px 18px; border: 0; border-radius: calc(20px * var(--radius-scale)); overflow: hidden;
		color: var(--text); text-align: start; font: inherit; background: linear-gradient(180deg, var(--sheet-a), var(--sheet-b)); box-shadow: var(--theme-card, var(--edge), var(--drop));
		transition: transform var(--dur) var(--ease-out), box-shadow var(--dur) var(--ease-out), opacity var(--dur-fast) var(--ease-out);
	}
	a.tile { cursor: pointer; }
	a.tile:hover { box-shadow: 0 0 0 1px var(--line-strong, var(--line)); }
	a.tile:focus-visible { outline: none; box-shadow: var(--focus-ring); }
	a.tile:hover :global(.go) { color: var(--text); transform: translateX(2px); }
	.tile.att { padding-inline: 10px; position: relative; overflow: hidden; }
	@media (max-width: 767px) { .tile.att { padding-inline: 6px; } }
	.head { display: flex; align-items: center; gap: 10px; min-width: 0; }
	.lab { flex: 1; min-width: 0; margin: 0; font: 600 14px / 1.3 var(--font-ui); letter-spacing: -0.005em; color: var(--text); overflow: clip visible; text-overflow: ellipsis; white-space: nowrap; }
	.num, .word { margin-top: auto; }
	.num { font: 800 40px / 1 var(--font-display); letter-spacing: -0.04em; font-variant-numeric: tabular-nums; white-space: nowrap; }
	.num small { margin-inline-start: 5px; font: 500 13px / 1 var(--font-ui); letter-spacing: 0; color: var(--text-muted); }
	.word { font: 700 20px / 1.1 var(--font-display); letter-spacing: -0.025em; }
	.sm { margin-top: 5px; font: var(--t-footnote); color: var(--text-muted); overflow: hidden; overflow-wrap: anywhere; display: -webkit-box; -webkit-line-clamp: 2; line-clamp: 2; -webkit-box-orient: vertical; }
	.stat > .num + .sm:not(:has(+ .sm)), .stat > .word + .sm:not(:has(+ .sm)) { min-height: 2.6em; }
	.tile.run18 { grid-column: span 1; }
	/* P7: a one-line caption over a bordered box with a divider between the two figures. */
	.p7s { margin-top: auto; white-space: nowrap; overflow: hidden; text-overflow: ellipsis; }
	.p7 { display: flex; margin-top: 6px; border: 1px solid var(--line); border-radius: calc(12px * var(--radius-scale, 1)); background: color-mix(in srgb, var(--text) 3%, transparent); }
	.p7 > span { flex: 1; min-width: 0; display: flex; flex-direction: column; padding: 6px 10px; }
	.p7 > span + span { border-inline-start: 1px solid var(--line); }
	.p7 b { font-size: 22px; line-height: 24px; font-weight: 700; font-variant-numeric: tabular-nums; white-space: nowrap; }
	.p7 b.bad { color: var(--fail-text); }
	.p7 b.warn { color: var(--wait); }
	.p7 i { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-style: normal; font-size: 11px; line-height: 15px; color: var(--text-3); }
	@media (max-width: 767px) { .p7 > span { padding: 5px 8px; } }
	.run18 > .num, .run18 > .sm, .run18 > .word { align-self: center; text-align: center; }
	.run18 > .num { margin-top: auto; font-size: 34px; }
	.run18 > .sm { margin-top: 6px; }
	.run18 > .sm:last-child { margin-bottom: auto; }
	@media (max-width: 767px) { .run18 > .num { font-size: 27px; } }
	.dl .num, .dl > .word { margin-top: 14px; }
	.flow { list-style: none; margin: 14px 0 0; padding: 0; display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); border-radius: var(--r-card); background: var(--well); box-shadow: inset 0 0 0 1px var(--line); }
	.flow li { position: relative; min-width: 0; padding: 9px 12px; display: flex; flex-direction: column; gap: 2px; }
	.flow li + li::before { content: ''; position: absolute; inset-inline-start: 0; top: 10px; bottom: 10px; width: 1px; background: var(--line); }
	.flow b { font: 700 18px / 1.1 var(--font-display); letter-spacing: -0.02em; font-variant-numeric: tabular-nums; }
	.flow span { font: var(--t-footnote); color: var(--text-muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
	.dl-list { list-style: none; margin: auto 0 0; padding: 0; display: flex; flex-direction: column; gap: 8px; }
	.dl-list li { display: grid; grid-template-columns: minmax(0, 1fr) auto; gap: 3px 10px; font: var(--t-footnote); }
	.dl-list b { font-weight: 600; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
	.dl-list span { color: var(--text-muted); font-variant-numeric: tabular-nums; white-space: nowrap; }
	.pb { grid-column: 1 / -1; display: block; height: 4px; border-radius: calc(4px * var(--radius-scale, 1)); background: var(--track); overflow: hidden; }
	.pb i { display: block; height: 100%; border-radius: inherit; background: var(--info); }
	.quiet { margin-top: 14px; font: var(--t-callout); color: var(--text-muted); }
	.count { flex: none; min-width: 24px; height: 24px; padding: 0 7px; display: grid; place-items: center; border-radius: var(--r-pill); background: var(--fail); color: light-dark(#fff, #17171b); font: 700 12px / 1 var(--font-ui); font-variant-numeric: tabular-nums; }
	.count.wait { background: var(--wait); }
	.fixes { list-style: none; margin: 10px -8px 0; padding: 0; display: flex; flex-direction: column; min-height: 0; }
	.fixes li + li { box-shadow: inset 0 1px 0 var(--line); }
	.fix { display: flex; align-items: center; gap: 12px; min-height: 50px; padding: 0 8px; border-radius: var(--r-btn); color: inherit; transition: background var(--dur-fast) var(--ease-out); }
	.fix:hover { background: var(--well); }
	.tone { flex: none; width: 8px; height: 8px; border-radius: 50%; background: var(--fail); }
	.tone.wait { background: var(--wait); }
	.tone.ok { background: var(--ok); }
	.ft { flex: 1; min-width: 0; display: flex; flex-direction: column; gap: 1px; }
	.ft b { font: 600 14px / 1.3 var(--font-ui); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
	.ft > span:last-child { font: var(--t-footnote); color: var(--text-muted); overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
	.fa { flex: none; display: inline-flex; align-items: center; gap: 2px; color: var(--text-muted); font: 500 13px / 1 var(--font-ui); white-space: nowrap; }
	.passed { list-style: none; margin: 14px 0 0; padding: 0; display: flex; flex-wrap: wrap; gap: 6px; overflow: hidden; }
	.passed li { display: inline-flex; align-items: center; gap: 5px; height: 28px; padding: 0 10px 0 8px; border-radius: var(--r-pill); background: var(--well); box-shadow: inset 0 0 0 1px var(--line); font: var(--t-footnote); color: var(--text-muted); white-space: nowrap; }
	.passed li :global(.icon) { color: var(--ok); }
	.again { margin-top: 12px; }
	.meta { display: flex; align-items: center; gap: 6px; margin-top: 0; }
	.fix:focus-visible, .more:focus-visible { outline: none; box-shadow: var(--focus-ring); }
	.more { position: relative; margin-top: auto; align-self: flex-start; display: inline-flex; align-items: center; gap: 2px; min-height: 28px; border-radius: calc(8px * var(--radius-scale, 1)); color: var(--accent-text); font: 600 13px / 1 var(--font-ui); }
	.more::after { content: ''; position: absolute; inset: -8px 0; }
	.more:hover { text-decoration: underline; text-underline-offset: 3px; }
	@container home (min-width: 761px) and (max-width: 1000px) {
		.tile { padding-inline: 14px; }
		.head { gap: 8px; }
		.lab { font-size: 13px; }
		.word { font-size: 16px; white-space: nowrap; overflow: clip visible; text-overflow: ellipsis; }
		.num { font-size: 32px; }
	}
	@container home (max-width: 760px) {
		.tile { padding: 12px 14px; border-radius: calc(18px * var(--radius-scale)); }
		.head { gap: 8px; }
		.lab { font-size: 13px; }
		.num { font-size: 30px; }
		.num small { font-size: 12px; margin-inline-start: 4px; }
		.word { font-size: 17px; }
		.sm { line-height: 1.3; display: block; white-space: nowrap; overflow: clip visible; text-overflow: ellipsis; }
		.dl .num, .dl > .word { margin-top: 10px; }
		.flow { margin-top: 10px; }
		.flow li { padding: 7px 10px; }
		.fixes { margin-top: 6px; }
		.fix { min-height: 44px; }
		.passed { margin-top: 8px; max-height: 130px; }
	}
	/* Phones: the big tiles have less room, so two downloads show and the problem rows keep only their arrow. */
	@container home (max-width: 560px) {
		.dl-list li:nth-child(n + 3) { display: none; }
		.act { display: none; }
		/* The Downloading tile takes the height its rows need instead of two fixed rows (it left ~90px empty on a phone). */
		:global(.bento) > .tile.big.dl { grid-row: span 1; }
		.lab, .flow span { white-space: normal; overflow: visible; text-overflow: clip; overflow-wrap: break-word; hyphens: auto; }
		.stat:not(.dl, .big, .tall) > .num, .stat:not(.dl, .big, .tall) > .word { min-height: 38px; margin-top: 6px; }
	}
	@container home (max-width: 340px) {
		.tile { padding-inline: 12px; }
		.head { gap: 7px; }
		.lab { font-size: 12.5px; letter-spacing: -0.012em; }
	}
	@media (forced-colors: active) {
		.tile, .flow, .passed li { border: 1px solid CanvasText; }
		.pb, .tone, .count { forced-color-adjust: none; }
		.pb { outline: 1px solid CanvasText; outline-offset: -1px; }
	}
</style>
