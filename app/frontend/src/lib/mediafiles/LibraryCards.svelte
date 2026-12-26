<!-- Settings › Libraries: one card per library (type, folder, free space) with a tab per media type; each card opens that library on the Folders page. Types turned off show as a greyed card pointing to System › Features. -->
<script lang="ts">
	import { onMount } from 'svelte';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { api, message } from '#lib/core/api.ts';
	import { bytes } from '#lib/core/format.ts';
	import { to } from '#lib/core/paths.ts';
	import type { LibraryFolder } from '#lib/core/types.ts';
	import Icon from '#lib/ui/Icon.svelte';
	import LoadError from '#lib/ui/LoadError.svelte';
	import { partsNow } from './parts.svelte.ts';

	type Kind = 'movie' | 'show' | 'music';
	const KINDS: { kind: Kind; part: string; icon: 'film' | 'tv' | 'music' }[] = [
		{ kind: 'movie', part: 'movies', icon: 'film' },
		{ kind: 'show', part: 'shows', icon: 'tv' },
		{ kind: 'music', part: 'music', icon: 'music' }
	];

	let folders = $state<LibraryFolder[] | null>(null);
	let error = $state('');
	let tab = $state<Kind | 'all'>('all');

	const isOn = (part: string) => {
		const p = partsNow.answer?.parts.find((x) => x.part === part);
		return !p || (p.on !== false && !p.hidden_for_you);
	};
	const onKinds = $derived(KINDS.filter((k) => isOn(k.part)));
	const offKinds = $derived(KINDS.filter((k) => !isOn(k.part)));
	const shown = $derived((folders ?? []).filter((f) => (tab === 'all' ? onKinds.some((k) => k.kind === (f.kind || 'movie')) : (f.kind || 'movie') === tab)));

	onMount(() => void load());

	async function load() {
		try {
			folders = (await api.get<{ library_folders: LibraryFolder[] }>('/library-folders')).library_folders;
			error = '';
		} catch (e) {
			error = message(e);
		}
	}

	const kindWord = (k: string) => (k === 'show' ? t('mediafiles.libraryCards.shows') : k === 'music' ? t('mediafiles.libraryCards.music') : t('mediafiles.libraryCards.movies'));
	const iconOf = (k: string) => KINDS.find((x) => x.kind === (k || 'movie'))?.icon ?? 'film';
</script>

<section class="libs" aria-labelledby="libs-h" data-testid="library-cards">
	<h2 id="libs-h" class="sr-only">{t('mediafiles.libraryCards.title')}</h2>
	{#if onKinds.length > 1}
		<div class="tabs" role="tablist" aria-label={t('mediafiles.libraryCards.types')}>
			<button type="button" role="tab" aria-selected={tab === 'all'} class:on={tab === 'all'} onclick={() => (tab = 'all')}>{t('mediafiles.libraryCards.all')}</button>
			{#each onKinds as k (k.kind)}
				<button type="button" role="tab" aria-selected={tab === k.kind} class:on={tab === k.kind} onclick={() => (tab = k.kind)}>{kindWord(k.kind)}</button>
			{/each}
		</div>
	{/if}
	{#if error}
		<LoadError hasData={false} message={error} onretry={load} />
	{:else if folders}
		<ul class="grid">
			{#each shown as f (f.id)}
				<li>
					<a class="lib card" href={to('/settings/library-folders') + '#folder-' + f.id} data-testid="library-card">
						<span class="ic"><Icon name={iconOf(f.kind)} size={20} /></span>
						<span class="txt">
							<strong>{f.label || f.path}</strong>
							<span class="kind">{kindWord(f.kind)}</span>
							<bdi class="path" dir="ltr">{f.path}</bdi>
							{#if f.free_space > 0}<span class="free">{t('mediafiles.libraryCards.free', { size: bytes(f.free_space) })}</span>{/if}
						</span>
						<Icon name="chevronRight" size={16} />
					</a>
				</li>
			{/each}
			<li>
				<a class="lib card add" href={to('/settings/library-folders?add')} data-testid="add-library">
					<span class="ic"><Icon name="plus" size={20} /></span>
					<span class="txt"><strong>{t('mediafiles.libraryCards.add')}</strong></span>
				</a>
			</li>
			{#if tab === 'all'}
				{#each offKinds as k (k.kind)}
					<li>
						<a class="lib card off" href={to('/settings/parts')} data-testid="library-off">
							<span class="ic"><Icon name={k.icon} size={20} /></span>
							<span class="txt"><strong>{kindWord(k.kind)}</strong><span class="kind">{t('mediafiles.libraryCards.turnOn')}</span></span>
						</a>
					</li>
				{/each}
			{/if}
		</ul>
		<p class="more">
			<a href={to('/settings/title-defaults')}>{t('mediafiles.libraryCards.newTitles')} ›</a>
			{#if isOn('music')}<a href={to('/settings/music')}>{t('mediafiles.libraryCards.newMusic')} ›</a>{/if}
		</p>
	{/if}
</section>

<style>
	.libs { margin-bottom: 28px; }
	.tabs { display: flex; flex-wrap: wrap; gap: 6px; margin-bottom: 14px; }
	.tabs button { min-height: 36px; padding: 0 14px; border-radius: calc(10px * var(--radius-scale, 1)); color: var(--text-muted); font: var(--t-callout); font-weight: 500; }
	.tabs button:hover { color: var(--text); background: color-mix(in srgb, var(--text) 5%, transparent); }
	.tabs button.on { color: var(--text); background: var(--surface-2); box-shadow: 0 0 0 1px var(--line); }
	.grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(240px, 1fr)); gap: 14px; margin: 0; padding: 0; list-style: none; }
	.lib { display: flex; align-items: flex-start; gap: 12px; height: 100%; min-height: 96px; padding: 16px !important; color: var(--text); text-decoration: none; transition: background var(--dur-fast) var(--ease-out); }
	.lib:hover { background: color-mix(in srgb, var(--text) 4%, var(--surface-1)); }
	.lib > :global(.icon:last-child) { margin-inline-start: auto; color: var(--text-muted); flex: none; align-self: center; }
	.ic { display: grid; place-items: center; flex: none; width: 36px; height: 36px; border-radius: 10px; background: var(--accent-soft); color: var(--accent-text); }
	.txt { display: block; min-width: 0; flex: 1; }
	.txt strong { display: block; font: 600 15px/1.3 var(--font-ui); overflow: clip visible; text-overflow: ellipsis; white-space: nowrap; }
	.kind, .path, .free { display: block; margin-top: 2px; color: var(--text-muted); font: 400 13px/1.35 var(--font-ui); }
	.path { overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-family: var(--font-mono, monospace); font-size: 12px; }
	.add { align-items: center; border-style: dashed; }
	.off { opacity: 0.55; }
	.more { display: flex; flex-wrap: wrap; gap: 4px 20px; margin: 12px 2px 0; font: var(--t-subhead); }
	.more a { color: var(--accent-text); min-height: 32px; display: inline-flex; align-items: center; }
	@media (prefers-reduced-motion: reduce) { .lib { transition: none; } }
</style>
