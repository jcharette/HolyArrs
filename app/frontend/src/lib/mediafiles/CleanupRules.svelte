<!-- Settings: clean-up rules. A rule is saved in Preview; its preview lists every title it would pick and why, and only a rule previewed in the last day can be turned on. Picked titles wait on Leaving soon before they go to Recently deleted. -->
<script lang="ts">
	import { onMount } from 'svelte';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { api, message } from '#lib/core/api.ts';
	import { bytes } from '#lib/core/format.ts';
	import { to } from '#lib/core/paths.ts';
	import { toasts } from '#lib/core/toasts.svelte.ts';
	import Button from '#lib/ui/Button.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { ask } from '#lib/ui/ask.svelte.ts';
	import { draftOf, draftReady, emptyDraft, mayTurnOn, ruleBody, ruleLine, skipWords, whyWords, type CleanupPreview, type CleanupRule, type RuleDraft, type RuleList, type RuleState } from './cleanup-rules.ts';

	let { folders = [] }: { folders?: { id: number; kind: string; label: string; path: string }[] } = $props();

	let list = $state<RuleList | null>(null);
	let users = $state<{ id: number; name: string }[]>([]);
	let error = $state('');
	let editing = $state<CleanupRule | null>(null);
	let draft = $state<RuleDraft>(emptyDraft());
	let editOpen = $state(false);
	let saving = $state(false);
	let preview = $state<CleanupPreview | null>(null);
	let previewOf = $state('');
	let previewOpen = $state(false);
	const kindFolders = $derived(folders.filter((f) => f.kind === draft.kind));

	onMount(() => {
		void load();
		void api.get<{ users: { id: number; name: string }[] }>('/users').then((r) => (users = r.users ?? []), () => {});
	});

	async function load() {
		try {
			list = await api.get<RuleList>('/library/cleanup-rules');
			error = '';
		} catch (e) {
			error = message(e);
		}
	}

	function openNew() {
		editing = null;
		// Without watch history the Finished condition can't be unticked, so it starts off.
		draft = { ...emptyDraft(), finished: !!list?.watch_history };
		editOpen = true;
	}

	function openEdit(r: CleanupRule) {
		editing = r;
		draft = draftOf(r);
		editOpen = true;
	}

	async function save() {
		saving = true;
		try {
			if (editing) await api.put(`/library/cleanup-rules/${editing.id}`, ruleBody(draft));
			else await api.post('/library/cleanup-rules', ruleBody(draft));
			editOpen = false;
			toasts.push(t('mediafiles.cleanup.saved'), 'ok');
			await load();
		} catch (e) {
			toasts.push(t('mediafiles.cleanup.saveFailed'), 'fail', { body: message(e) });
		} finally {
			saving = false;
		}
	}

	async function setState(r: CleanupRule, state: RuleState) {
		try {
			await api.put(`/library/cleanup-rules/${r.id}`, { ...ruleBody(draftOf(r)), state });
			await load();
		} catch (e) {
			toasts.push(t('mediafiles.cleanup.saveFailed'), 'fail', { body: message(e) });
		}
	}

	async function remove(r: CleanupRule) {
		if (!(await ask(t('mediafiles.cleanup.removeAsk', { name: r.name }), { yes: t('mediafiles.cleanup.remove'), danger: true }))) return;
		try {
			await api.del(`/library/cleanup-rules/${r.id}`);
			await load();
		} catch (e) {
			toasts.push(t('mediafiles.cleanup.saveFailed'), 'fail', { body: message(e) });
		}
	}

	async function showPreview(r: CleanupRule | null) {
		preview = null;
		previewOf = r?.name ?? draft.name;
		previewOpen = true;
		try {
			preview = r ? await api.get<CleanupPreview>(`/library/cleanup-rules/${r.id}/preview`) : await api.post<CleanupPreview>('/library/cleanup-rules/preview', ruleBody(draft));
			if (r) await load();
		} catch (e) {
			previewOpen = false;
			toasts.push(t('mediafiles.cleanup.previewFailed'), 'fail', { body: message(e) });
		}
	}

	async function keep(id: number) {
		try {
			await api.put(`/titles/${id}/keep`, { keep: true });
			if (preview) {
				const gone = preview.matches.find((m) => m.title_id === id)?.bytes ?? 0;
				preview = { ...preview, matches: preview.matches.filter((m) => m.title_id !== id), bytes: Math.max(0, preview.bytes - gone) };
			}
			toasts.push(t('mediafiles.cleanup.kept'), 'ok');
		} catch (e) {
			toasts.push(t('mediafiles.cleanup.saveFailed'), 'fail', { body: message(e) });
		}
	}

	const stateWord = (s: RuleState) => t(`mediafiles.cleanup.state.${s}`);
	const numberOrNull = (v: string) => (v.trim() === '' ? null : Math.max(0, Math.min(3650, Math.round(Number(v)) || 0)));
</script>

<div class="cleanup" data-testid="cleanup-rules">
	{#if error}<p class="form-error" role="alert">{error}</p>{/if}
	{#if list && !list.watch_history}<p class="hint">{t('mediafiles.cleanup.watchOffHint')}</p>{/if}
	{#if list}
		{#if list.rules.length}
			<ul class="rules">
				{#each list.rules as r (r.id)}
					<li class="rule" data-testid="cleanup-rule">
						<div class="head">
							<b class="name">{r.name}</b>
							<span class="chip {r.state === 'on' ? 'ok' : ''}">{stateWord(r.state)}</span>
						</div>
						<p class="xs muted">{ruleLine(r)}</p>
						<div class="acts">
							<Button size="sm" icon="eye" onclick={() => showPreview(r)}>{t('mediafiles.cleanup.preview')}</Button>
							{#if r.state === 'on'}
								<Button size="sm" onclick={() => setState(r, 'off')}>{t('mediafiles.cleanup.turnOff')}</Button>
							{:else}
								<Button size="sm" variant="primary" disabled={!mayTurnOn(r)} title={mayTurnOn(r) ? undefined : t('mediafiles.cleanup.previewFirst')} onclick={() => setState(r, 'on')}>{t('mediafiles.cleanup.turnOn')}</Button>
							{/if}
							<Button size="sm" icon="pencil" onclick={() => openEdit(r)}>{t('mediafiles.cleanup.edit')}</Button>
							<Button size="sm" icon="trash" variant="destructive" onclick={() => remove(r)}>{t('mediafiles.cleanup.remove')}</Button>
						</div>
						{#if r.state !== 'on' && !mayTurnOn(r)}<p class="xs muted">{t('mediafiles.cleanup.previewFirst')}</p>{/if}
					</li>
				{/each}
			</ul>
		{:else}
			<p class="hint">{t('mediafiles.cleanup.none')}</p>
		{/if}
		<div><Button icon="plus" onclick={openNew} data-testid="cleanup-add">{t('mediafiles.cleanup.add')}</Button> <Button href={to('/library/leaving-soon')} icon="clock">{t('mediafiles.cleanup.leavingSoon')}</Button></div>
	{/if}
</div>

<Sheet bind:open={editOpen} title={editing ? t('mediafiles.cleanup.edit') : t('mediafiles.cleanup.add')}>
	<form class="editor" onsubmit={(e) => { e.preventDefault(); void save(); }}>
		<label class="row-f">{t('mediafiles.cleanup.name')}<input class="input" bind:value={draft.name} maxlength="100" required data-testid="cleanup-name" /></label>
		<label class="row-f">{t('mediafiles.cleanup.kind')}
			<select class="input" bind:value={draft.kind} onchange={() => (draft.folder = null)}>
				<option value="movie">{t('mediafiles.cleanup.movies')}</option>
				<option value="show">{t('mediafiles.cleanup.shows')}</option>
			</select>
		</label>
		<label class="row-f">{t('mediafiles.cleanup.folder')}
			<select class="input" value={draft.folder === null ? '' : String(draft.folder)} onchange={(e) => (draft.folder = e.currentTarget.value ? Number(e.currentTarget.value) : null)}>
				<option value="">{t('mediafiles.cleanup.allFolders')}</option>
				{#each kindFolders as f (f.id)}<option value={String(f.id)}>{f.label || f.path}</option>{/each}
			</select>
		</label>
		<fieldset>
			<legend>{t('mediafiles.cleanup.when')}</legend>
			<label class="cond"><input type="checkbox" bind:checked={draft.finished} disabled={!list?.watch_history} /> {t('mediafiles.cleanup.finished')}
				<input class="input num" type="number" min="0" max="3650" inputmode="numeric" bind:value={draft.finishedDays} disabled={!draft.finished} aria-label={t('mediafiles.cleanup.days')} /> {t('mediafiles.cleanup.daysAgo')}</label>
			{#if draft.finished && list?.people.length}
				<div class="people">
					<span class="xs muted">{t('mediafiles.cleanup.who')}</span>
					{#each list.people as p (p.key)}
						<label class="who"><input type="checkbox" checked={draft.people.includes(p.key)} onchange={(e) => (draft.people = e.currentTarget.checked ? [...draft.people, p.key] : draft.people.filter((k) => k !== p.key))} /> {p.name} <span class="xs muted">{p.server}</span></label>
					{/each}
					{#each draft.people.filter((k) => !list?.people.some((p) => p.key === k)) as k (k)}
						<label class="who"><input type="checkbox" checked onchange={() => (draft.people = draft.people.filter((x) => x !== k))} /> {t('mediafiles.cleanup.goneWho')}</label>
					{/each}
				</div>
			{/if}
			<label class="cond">{t('mediafiles.cleanup.lastWatched')}
				<input class="input num" type="number" min="0" max="3650" inputmode="numeric" disabled={!list?.watch_history} value={draft.lastWatched ?? ''} oninput={(e) => (draft.lastWatched = numberOrNull(e.currentTarget.value))} aria-label={t('mediafiles.cleanup.days')} /> {t('mediafiles.cleanup.daysAgo')}</label>
			<label class="cond">{t('mediafiles.cleanup.addedUnwatched')}
				<input class="input num" type="number" min="0" max="3650" inputmode="numeric" disabled={!list?.watch_history} value={draft.addedUnwatched ?? ''} oninput={(e) => (draft.addedUnwatched = numberOrNull(e.currentTarget.value))} aria-label={t('mediafiles.cleanup.days')} /> {t('mediafiles.cleanup.daysAgo')}</label>
			{#if users.length}
				<div class="people">
					<span class="xs muted">{t('mediafiles.cleanup.askedBy')}</span>
					{#each users as u (u.id)}
						<label class="who"><input type="checkbox" checked={draft.askedBy.includes(u.id)} onchange={(e) => (draft.askedBy = e.currentTarget.checked ? [...draft.askedBy, u.id] : draft.askedBy.filter((k) => k !== u.id))} /> {u.name}</label>
					{/each}
				</div>
			{/if}
			<label class="cond">{t('mediafiles.cleanup.inCollection')}
				<input class="input" bind:value={draft.collection} maxlength="100" placeholder={t('mediafiles.cleanup.collectionExample')} data-testid="cleanup-collection" /></label>
			<p class="xs muted">{t('mediafiles.cleanup.collectionHint')}</p>
			<p class="xs muted">{t('mediafiles.cleanup.allMust')}</p>
		</fieldset>
		<label class="row-f">{t('mediafiles.cleanup.grace')}<input class="input num" type="number" min="0" max="365" inputmode="numeric" bind:value={draft.grace} required /></label>
		<label class="cond tick"><input type="checkbox" bind:checked={draft.neverAdd} /> {t('mediafiles.cleanup.neverAdd')}</label>
		<label class="cond tick"><input type="checkbox" bind:checked={draft.plexLabel} /> {t('mediafiles.cleanup.serverMark')}</label>
		<p class="xs muted">{t('mediafiles.cleanup.safety')}</p>
		<div class="acts">
			<Button variant="primary" type="submit" disabled={!draftReady(draft) || saving} busy={saving}>{t('mediafiles.cleanup.save')}</Button>
			<Button icon="eye" disabled={!draftReady(draft)} onclick={() => showPreview(null)}>{t('mediafiles.cleanup.preview')}</Button>
		</div>
	</form>
</Sheet>

<Sheet bind:open={previewOpen} title={t('mediafiles.cleanup.previewOf', { name: previewOf })}>
	{#if !preview}
		<p class="hint">{t('mediafiles.cleanup.loading')}</p>
	{:else}
		<p class="hint" data-testid="cleanup-preview-line">{t('mediafiles.cleanup.previewLine', { n: preview.matches.length, size: bytes(preview.bytes), total: preview.folder_titles })}</p>
		{#if preview.unread}<p class="form-error" role="alert">{t('mediafiles.cleanup.unread')}</p>{/if}
		{#if preview.too_wide}<p class="form-error" role="alert">{t('mediafiles.cleanup.tooWide')}</p>{/if}
		{#if !preview.unread && !preview.matches.length && !preview.skipped.length}<p class="hint">{t('mediafiles.cleanup.nothing')}</p>{/if}
		<ul class="found">
			{#each preview.matches as m (m.title_id)}
				<li data-testid="cleanup-match">
					<span class="what"><a href={to(`/library/${m.title_id}`)}><b>{m.name}</b></a>{#if m.year}<span class="muted">{` (${m.year})`}</span>{/if}<br /><span class="xs muted">{whyWords(m.why)} · {bytes(m.bytes)}</span></span>
					<Button size="sm" onclick={() => keep(m.title_id)}>{t('mediafiles.cleanup.keep')}</Button>
				</li>
			{/each}
			{#each preview.skipped as m (m.title_id)}
				<li class="skipped" data-testid="cleanup-skipped">
					<span class="what"><b>{m.name}</b>{#if m.year}<span class="muted">{` (${m.year})`}</span>{/if}<br /><span class="xs muted">{skipWords(m.skip)}</span></span>
				</li>
			{/each}
		</ul>
	{/if}
</Sheet>

<style>
	/* Settings cards give their rows side padding only; the top line would touch the card's edge. */
	.cleanup { display: grid; gap: var(--s-3); min-width: 0; padding-block: 14px; }
	.rules, .found { margin: 0; padding: 0; list-style: none; display: grid; gap: var(--s-2); min-width: 0; }
	.rule { border: 1px solid var(--line); border-radius: var(--r-2, 10px); padding: var(--s-3); display: grid; gap: var(--s-2); min-width: 0; }
	.head { display: flex; align-items: center; justify-content: space-between; gap: var(--s-2); min-width: 0; }
	.name { overflow-wrap: anywhere; min-width: 0; }
	.chip { flex: none; }
	.acts { display: flex; flex-wrap: wrap; gap: var(--s-2); }
	.editor { display: grid; gap: var(--s-3); min-width: 0; }
	.row-f { display: grid; gap: 4px; min-width: 0; }
	fieldset { border: 0; margin: 0; padding: 0; display: grid; gap: var(--s-2); min-width: 0; }
	legend { padding: 0; margin-bottom: var(--s-1); font-weight: 600; }
	.cond { display: flex; flex-wrap: wrap; align-items: center; gap: 6px; overflow-wrap: anywhere; }
	.tick { flex-wrap: nowrap; }
	.tick input { flex: none; }
	.num { width: 6em; }
	.people { display: flex; flex-wrap: wrap; gap: var(--s-1) var(--s-3); padding-left: var(--s-4); min-width: 0; }
	.who { display: inline-flex; align-items: center; gap: 6px; overflow-wrap: anywhere; }
	.found li { display: flex; align-items: center; justify-content: space-between; gap: var(--s-3); padding: 8px 0; border-top: 1px solid var(--line); min-width: 0; }
	.found li:first-child { border-top: 0; }
	.what { min-width: 0; overflow-wrap: anywhere; }
	.skipped { opacity: 0.7; }
</style>
