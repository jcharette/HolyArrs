<!-- The Languages tab of Add-ons: every language with its own Install or Remove. Any number
     of packs can be installed or removed at any time, and installed ones show in the language picker. -->
<script lang="ts">
	import { appLocale, lang, t, type Locale } from '#lib/core/i18n/i18n.svelte.ts';
	import { listLanguages, installLanguage, removeLanguage, packs, type LanguageRow } from '#lib/core/i18n/language-packs.svelte.ts';
	import { session } from '#lib/core/session.svelte.ts';
	import { toasts } from '#lib/core/toasts.svelte.ts';
	import { api, message } from '#lib/core/api.ts';
	import Icon from '#lib/ui/Icon.svelte';
	import './abox.css';
	import Menu from '#lib/ui/Menu.svelte';
	import { saveLanguage } from '#lib/accounts/index.ts';
	import LoadError from '#lib/ui/LoadError.svelte';
	import { SkSettings } from '#lib/ui/sk/index.ts';
	import { onMount, tick } from 'svelte';
	import AddOnHub from './AddOnHub.svelte';
	import AddSheet from './AddSheet.svelte';
	let addOpen = $state(false);
	import { englishName, languageAction, languageAfterRemove, languageHistory, matchLanguage, nameIn, ownName, sortLanguageRows } from './languages.ts';
	import { flagSvg } from './flags.ts';


	let rows = $state<LanguageRow[]>([]);
	let loaded = $state(false);
	let error = $state('');
	let offline = $state(false);
	let removing = $state<Locale | null>(null);
	const owner = $derived(session.s.role === 'owner');
	type Key = 'name' | 'country' | 'downloads' | 'size';
	// Most popular first; a column heading sorts by that column, again to flip it.
	let sort = $state<{ key: Key; dir: 1 | -1 }>({ key: 'downloads', dir: -1 });
	// The top bar's Sort menu shows the same order: Most popular or Name, none for the other columns.
	const menuSort = {
		get value() {
			return sort.key === 'downloads' && sort.dir === -1 ? 'first' : sort.key === 'name' && sort.dir === 1 ? 'name' : '';
		},
		set value(v: string) {
			sort = v === 'name' ? { key: 'name', dir: 1 } : { key: 'downloads', dir: -1 };
		}
	};
	function sortOn(key: Key) {
		sort = sort.key === key ? { key, dir: sort.dir === 1 ? -1 : 1 } : { key, dir: key === 'downloads' || key === 'size' ? -1 : 1 };
	}
	const sizeOf = (r: LanguageRow) => (r.size ? t('plugins.languageSize', { n: Math.max(1, Math.round(r.size / 1024)) }) : '');
	const stateOf = (r: LanguageRow) => t(r.state === 'built_in' ? 'plugins.languageBuiltIn' : r.state === 'installed' ? 'plugins.languageInstalled' : r.state === 'failed' ? 'plugins.languageFailed' : 'plugins.stateNotInstalled');
	const items = $derived.by(() => {
		const by = new Intl.Collator(appLocale());
		const list = sortLanguageRows(rows).map((r) => ({ key: r.code, name: ownName(r.code), about: englishName(r.code), mark: r.code.split('-')[0].toUpperCase(), group: stateOf(r), fact: sizeOf(r), installed: r.state === 'built_in' || r.state === 'installed', lang: r.code, row: r, local: nameIn(r.code, appLocale() ?? 'en'), country: countryOf(r.code), region: regionOf(r.code) }));
		const val = (i: (typeof list)[number]) => (sort.key === 'downloads' ? (i.row.downloads ?? -1) : sort.key === 'size' ? (i.row.size ?? 0) : sort.key === 'country' ? i.country : i.local);
		return list.sort((a, b) => {
			const x = val(a), y = val(b);
			return (typeof x === 'string' ? by.compare(x, y as string) : x - (y as number)) * sort.dir || by.compare(a.local, b.local);
		});
	});
	// The region a flag's country is in, for the Region filter.
	const REGIONS: Record<string, string[]> = {
		americas: ['US', 'CA', 'BR', 'MX', 'AR', '419'],
		asia: ['CN', 'TW', 'HK', 'JP', 'KR', 'IN', 'BD', 'ID', 'MY', 'PH', 'VN', 'TH', 'PK', 'AF', 'NP', 'LK', 'MM', 'KH', 'UZ', 'KZ', 'AZ', 'GE', 'AM', 'MN', 'KG', 'LA', 'TJ'],
		middleEast: ['IL', 'IR', 'EG', 'SA', 'TR', 'IQ', 'AE'],
		africa: ['ET', 'TZ', 'ZA', 'KE', 'NG']
	};
	function regionOf(code: string) {
		const at = flagRegion(code);
		return Object.keys(REGIONS).find((k) => REGIONS[k].includes(at)) ?? 'europe';
	}
	const drops = $derived([
		{ id: 'status', label: t('downloads.fact.status'), seg: true, options: [{ id: 'installed', label: t('plugins.showInstalled') }, { id: 'not', label: t('plugins.stateNotInstalled') }] },
		{ id: 'region', label: t('plugins.languageRegion'), seg: true, options: (['europe', 'americas', 'asia', 'middleEast', 'africa'] as const).map((id) => ({ id, label: t(`plugins.region.${id}`) })) }
	]);
	function dropFits(i: (typeof items)[number], p: Record<string, string>) {
		const st = p.status ?? 'all';
		return (st === 'all' || (st === 'installed') === i.installed) && (!p.region || p.region === 'all' || p.region === i.region);
	}
	// The flag's country code: the code's own region, else the one the language is most used in.
	function flagRegion(code: string) {
		try {
			return code.split('-')[1]?.length === 2 ? code.split('-')[1].toUpperCase() : (new Intl.Locale(code).maximize().region ?? '');
		} catch {
			return '';
		}
	}
	// The country the flag stands for, named in the language on screen.
	function countryOf(code: string) {
		if (code === 'ku' || code === 'eo') return ''; // Their flags stand for no country.
		const at = flagRegion(code);
		try {
			return at ? (new Intl.DisplayNames([appLocale() ?? 'en', 'en'], { type: 'region' }).of(at) ?? '') : '';
		} catch {
			return '';
		}
	}
	// Your language: installed ones as segments, at most 4 (English and the one in use always among them), the rest behind "+N more".
	const mine = $derived(items.filter((i) => i.installed));
	const segs = $derived.by(() => {
		const must = mine.filter((i) => i.key === 'en' || i.key === lang.value);
		return [...must, ...mine.filter((i) => !must.includes(i))].slice(0, 4);
	});
	const rest = $derived(mine.filter((i) => !segs.includes(i)));
	let using = $state<Locale | null>(null);
	async function use(code: Locale) {
		if (using || code === lang.value) return;
		using = code;
		try {
			await saveLanguage(code);
		} catch (err) {
			toasts.push(t('accounts.language.failed'), 'fail', { body: message(err) });
		} finally {
			using = null;
		}
		// The pressed Use button becomes plain "In use" words: keep keyboard focus on the row.
		await tick();
		if (document.activeElement === document.body) (languageAction(document, code) ?? document.querySelector<HTMLElement>(`[data-testid="language-row"][data-id="${CSS.escape(code)}"] .st [tabindex]`))?.focus();
	}
	// The row's button is swapped (Install <-> Remove) when its state changes; put focus back on the new one.
	// Busy buttons stay focusable (aria-disabled), so focus never falls to the page meanwhile.
	async function refocus(code: Locale) {
		await tick();
		languageAction(document, code)?.focus();
	}

	async function load() {
		try {
			const l = await listLanguages();
			rows = l.languages;
			offline = !!l.offline;
			error = '';
		} catch (err) {
			error = message(err);
		}
		loaded = true;
	}
	async function add(code: Locale) {
		if (packs.busy === code || rows.find((r) => r.code === code)?.state === 'installing') return;
		if (!(await installLanguage(code))) toasts.push(t('accounts.language.failed'), 'fail');
		await load();
		await refocus(code);
	}
	async function drop(code: Locale) {
		if (removing === code) return;
		removing = code;
		try {
			await removeLanguage(code);
			// Removing the language in use goes back to the one used before it, else English.
			if (code === lang.value) {
				const left = rows.filter((r) => r.code !== code && (r.state === 'built_in' || r.state === 'installed')).map((r) => r.code);
				await use(languageAfterRemove(languageHistory(session.s.id), code, left) as Locale);
			}
		} catch (err) {
			toasts.push(t('plugins.languageRemoveFailed'), 'fail', { body: message(err) });
		} finally {
			removing = null;
		}
		await load();
		await refocus(code);
	}
	// The owner's Refresh fetches the signed lists now, as on Plugins.
	async function refresh() {
		const before = JSON.stringify(rows);
		try {
			if (owner) await api.post('/plugins/refresh');
			await load();
			if (error) throw new Error(error);
			const changed = JSON.stringify(rows) !== before;
			toasts.push(t(changed ? 'plugins.listUpdated' : 'plugins.listSame'), changed ? 'ok' : 'info');
		} catch {
			toasts.push(t('plugins.refreshFailed'), 'fail');
		}
	}
	onMount(load);
</script>

{#snippet action(i: (typeof items)[number])}
	{@const r = i.row}
	{@const wait = packs.busy === r.code || r.state === 'installing'}
	{@const canRemove = owner && r.state === 'installed' && r.code !== 'en'}
	<span class="abox" class:split={canRemove}>
	{#if i.installed}
		{#if r.code === lang.value}<span class="get step main" tabindex="-1"><Icon name="check" size={14} />{t('plugins.languageInUse')}</span>
		{:else}<button type="button" class="get main" aria-label={t('plugins.languageUseName', { name: i.name })} aria-disabled={using === r.code} onclick={() => use(r.code)} data-testid="language-use">{#if using === r.code}<span class="spin" aria-hidden="true"></span>{/if}{t('plugins.languageUse')}</button>{/if}
		{#if canRemove}<button type="button" class="get x" aria-label={t('plugins.removeName', { name: i.name })} title={t('plugins.removeName', { name: i.name })} aria-disabled={removing === r.code} onclick={() => drop(r.code)} data-testid="language-remove">{#if removing === r.code}<span class="spin" aria-hidden="true"></span>{:else}<Icon name="x" size={14} />{/if}</button>{/if}
	{:else if owner}<button type="button" class="get main" aria-label={r.state === 'failed' ? t('accounts.language.retry') : t('plugins.languageDownloadName', { name: i.name })} aria-disabled={wait || offline} title={offline ? t('plugins.offline') : undefined} onclick={() => !offline && add(r.code)} data-testid="language-install">{#if wait}<span class="spin" aria-hidden="true"></span>{:else}<Icon name={r.state === 'failed' ? 'refresh' : 'plus'} size={14} />{/if}{t(r.state === 'failed' ? 'accounts.language.retry' : 'plugins.languageDownload')}</button>{/if}
	</span>
{/snippet}

{#snippet yours()}
	<span class="mine"><span class="dlabel" aria-hidden="true">{t('plugins.yourLanguage')}</span><span class="seg" role="group" aria-label={t('plugins.yourLanguage')} data-testid="your-language">{#each segs as i (i.key)}<button type="button" title={i.name} aria-label={i.name} class:on={lang.value === i.key} aria-pressed={lang.value === i.key} aria-disabled={using != null} onclick={() => use(i.key as Locale)}><svg class="sflag" viewBox="0 0 30 20" aria-hidden="true">{@html flagSvg(i.key)}</svg><span class="lname">{i.name}</span></button>{/each}{#if rest.length}<Menu label={t('plugins.yourLanguage')} variant="button" align="end" width={220} text={t('plugins.languageMore', { n: rest.length })} items={rest.map((i) => ({ label: i.name, sub: i.local !== i.name ? i.local : undefined, onselect: () => use(i.key as Locale) }))} />{/if}</span><span class="one" title={mine.find((i) => i.key === lang.value)?.name}><svg class="sflag" viewBox="0 0 30 20" aria-hidden="true">{@html flagSvg(lang.value)}</svg><span class="oname" aria-hidden="true">{ownName(lang.value)}</span><select aria-label={t('plugins.yourLanguage')} value={lang.value} aria-disabled={using != null} onchange={(e) => use(e.currentTarget.value as Locale)}>{#each mine as i (i.key)}<option value={i.key}>{i.name}</option>{/each}</select></span></span>
{/snippet}

{#snippet head(key: Key, label: string, c = '')}
	<span class={c}><button type="button" class="sorter" class:on={sort.key === key} aria-pressed={sort.key === key} onclick={() => sortOn(key)}>{label}{#if sort.key === key}<span class="arrow">{sort.dir === 1 ? '↑' : '↓'}</span>{/if}</button></span>
{/snippet}

{#snippet list(shown: typeof items, show: (i: (typeof items)[number]) => void)}
	<div class="langs" data-testid="languages-list">
		<div class="cols head">
			<span></span>{@render head('name', t('plugins.sortName'))}{@render head('country', t('plugins.languageCountry'), 'c')}{@render head('downloads', t('plugins.languageDownloadsHead'), 'n dl')}{@render head('size', t('downloads.fact.size'), 'c n')}<span></span>
		</div>
		<ul>
			{#each shown as i (i.key)}
				<li class="cols" data-testid="language-row" data-id={i.key}>					<span class="lead"><svg class="flag" viewBox="0 0 30 20" aria-hidden="true">{@html flagSvg(i.key)}</svg></span>
					<span class="names" title={i.local}><span class="own">{i.local}</span>{#if i.name !== i.local}{' '}<bdi class="native" lang={i.lang}>({i.name})</bdi>{/if}</span>
					<span class="c local">{i.country}</span>
					<span class="n dl size">{i.row.downloads != null ? i.row.downloads.toLocaleString(appLocale()) : '—'}</span>
					<span class="c n size">{i.fact}</span>
					<span class="st">{@render action(i)}</span>
				</li>
			{/each}
		</ul>
	</div>
{/snippet}

{#if !loaded}
	<SkSettings rows={2} />
{:else if !rows.length}
	<LoadError hasData={false} message={error} onretry={load} />
{:else}
	<AddOnHub
		add={{ label: t('plugins.addLangTitle'), onclick: () => (addOpen = true) }}
		details={false}
		{items}
		{action}
		{list}
		art={flagSvg}
		chips={[]}
		fits={() => true}
		{drops}
		{dropFits}
		dropsAfter={mine.length > 1 ? yours : undefined}
		presorted
		showMenu={false}
		bind:sortBy={menuSort.value}
		match={(i, term) => matchLanguage(i.key, term) || [i.local, i.country].some((s) => s.toLocaleLowerCase().includes(term.trim().toLocaleLowerCase()))}
		firstSort={t('plugins.sortPopular')}
		groupLabel={t('downloads.fact.status')}
		factLabel={t('downloads.fact.size')}
		search={t('plugins.searchLanguages')}
		rowid="language-row"
		testid="languages"
		onrefresh={refresh}
		{offline}
	/>
{/if}

<AddSheet bind:open={addOpen} kind="language" />

<style>
	.langs { display: grid; gap: 4px; padding: 4px; }
	ul { display: grid; gap: 3px; margin: 0; padding: 0; list-style: none; }
	.cols { display: grid; grid-template-columns: 46px minmax(0, 2fr) minmax(0, 1fr) minmax(64px, 0.6fr) minmax(56px, 0.5fr) 196px; align-items: center; gap: var(--s-3); padding: 0 12px 0 14px; }
	.head { margin-top: 4px; color: var(--text-muted); font: var(--t-footnote); }
	.sorter { padding: 0; border: 0; background: none; color: inherit; font: inherit; white-space: nowrap; cursor: pointer; }
	.sorter.on { color: var(--text); }
	/* The arrow hangs outside the label so a centred heading stays over its values. */
	.sorter { position: relative; }
	.arrow { position: absolute; left: 100%; padding-left: 3px; }
	.sorter:focus-visible { outline: 2px solid color-mix(in srgb, var(--text, #fff) 35%, transparent); outline-offset: 2px; border-radius: 4px; }
	/* A finger needs 44px each way: a narrow label (Size) gets a centred 44px hit area; the arrow stays on top. */
	@media (pointer: coarse) {
		.sorter { min-height: 44px; }
		.sorter::after { content: ''; position: absolute; inset-block: 0; left: 50%; width: max(100%, 44px); transform: translateX(-50%); }
		.sorter .arrow { z-index: 1; }
	}
	/* Every column but Name is centred: heading and values on one axis. */
	.c, .n { text-align: center; }
	.head > :last-child, li > .st { justify-self: center; }
	li { position: relative; min-height: 50px; border-radius: var(--r-btn); background: var(--surface-1); box-shadow: 0 0 0 1px var(--line); }
	li > .st { pointer-events: auto; display: inline-flex; justify-content: center; gap: 6px; flex-wrap: wrap; }
	.lead { display: inline-flex; align-items: center; gap: 6px; }
	.flag { width: 32px; height: 22px; flex: none; border-radius: 4px; box-shadow: 0 0 0 1px var(--line-strong); }
	.names { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; }
	.native { color: var(--text-muted); font-size: 13px; }
	.local, .size { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; color: var(--text-muted); font-size: 13px; }
	.size { font-variant-numeric: tabular-nums; }
	li:hover { background: var(--surface-2); }
	.own { font: inherit; font-size: 13px; font-weight: 600; overflow: hidden; text-overflow: ellipsis; }
	.mine { display: inline-flex; flex-direction: column; gap: 4px; min-width: 0; }
	.dlabel { color: var(--text-muted); font: 600 11px/1.2 var(--font-ui); letter-spacing: 0.06em; text-transform: uppercase; }
	.seg { display: inline-flex; align-items: center; height: 36px; padding: 2px; border-radius: var(--r-btn); background: var(--surface-1); box-shadow: 0 0 0 1px var(--line); max-width: 100%; overflow-x: auto; scrollbar-width: none; }
	.seg > button, .seg :global(.trigger) { display: inline-flex; align-items: center; gap: 6px; height: 100%; padding: 0 10px; border: 0; border-radius: calc(var(--r-btn) - 2px); background: none; box-shadow: none; color: var(--text-muted); font: inherit; font-size: 13px; white-space: nowrap; cursor: pointer; flex: none; }
	.seg > button.on { background: var(--surface-3, var(--surface-2)); color: var(--text); }
	.seg > button:focus-visible, .seg :global(.trigger:focus-visible) { outline: 2px solid color-mix(in srgb, var(--text, #fff) 35%, transparent); outline-offset: 1px; }
	.sflag { width: 18px; height: 12px; border-radius: 2px; box-shadow: 0 0 0 1px var(--line-strong); }
	/* Compact steps, matched to the hub's filter row (fit-row.ts): smaller text, then no names, then one flag picker. */
	.one { display: none; position: relative; align-items: center; gap: 6px; height: 36px; padding: 0 28px 0 10px; border-radius: var(--r-btn); background: var(--surface-1); box-shadow: 0 0 0 1px var(--line); }
	.one select { position: absolute; inset: 0; width: 100%; opacity: 0; cursor: pointer; }
	.one:focus-within { box-shadow: 0 0 0 1.5px var(--text-muted); }
	.one::after { content: ''; position: absolute; top: 50%; right: 15px; width: 7px; height: 7px; border: solid var(--text-muted); border-width: 0 1.5px 1.5px 0; transform: translateY(-70%) rotate(45deg); pointer-events: none; }
	.oname { min-width: 0; overflow: hidden; text-overflow: ellipsis; white-space: nowrap; font-size: 13px; }
	@container (max-width: 420px) { .oname { display: none; } }
	.one .sflag { width: 21px; height: 14px; flex: none; }
	:global(:is([data-fit='1'], [data-fit='2'])) .seg > button, :global(:is([data-fit='1'], [data-fit='2'])) .seg :global(.trigger) { padding: 0 7px; font-size: 12px; }
	:global([data-fit='2']) .lname { display: none; }
	:global([data-fit='3']) .mine > .seg { display: none; }
	:global([data-fit='3']) .one { display: inline-flex; width: 100%; }
	/* Phone: a fixed last column keeps the headings over their values, and long names wrap so variants stay apart. */
	@container (max-width: 560px) { .cols { grid-template-columns: 32px minmax(0, 1fr) 52px 136px; gap: var(--s-2); padding: 0 8px 0 10px; } .c { display: none; } .names { white-space: normal; overflow-wrap: anywhere; padding-block: 4px; } }
</style>
