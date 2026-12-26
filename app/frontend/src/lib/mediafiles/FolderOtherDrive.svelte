<!-- Shown on a Library folder whose drive does not look like the one used before. The button says the drive there now is right; then the folder is checked again. -->
<script lang="ts">
	import { api } from '#lib/core/api.ts';
	import { t } from '#lib/core/i18n/i18n.svelte.ts';
	import { plainMessage } from '#lib/core/settings.ts';
	import { toasts } from '#lib/core/toasts.svelte.ts';
	import type { LibraryFolder } from '#lib/core/types.ts';
	import Button from '#lib/ui/Button.svelte';

	let { folder, canEdit, onsaved }: { folder: LibraryFolder; canEdit: boolean; onsaved: (n: LibraryFolder) => void } = $props();
	let busy = $state(false);

	async function use() {
		busy = true;
		try {
			await api.put<LibraryFolder>(`/library-folders/${folder.id}`, { this_drive: true });
			onsaved(await api.post<LibraryFolder>(`/library-folders/${folder.id}/check`));
		} catch (err) {
			toasts.push(t('settings.libraryFolders.couldntSave'), 'fail', { body: plainMessage(err) });
		} finally {
			busy = false;
		}
	}
</script>

<div class="other" data-testid="other-drive-{folder.id}">
	<p>{t('settings.libraryFolders.otherDrive')}</p>
	{#if canEdit}<Button type="button" {busy} disabled={busy} onclick={use}>{t('settings.libraryFolders.useThisDrive')}</Button>{/if}
</div>

<style>
	.other { padding: 4px 0 8px; }
	.other p { margin: 0 0 8px; font: 500 13px/1.45 var(--font-ui); color: var(--fail-text, var(--fail)); }
</style>
