// Adding a built-in site with one press, and the small line that says what it serves.
import { api } from '../core/api.ts';
import { appLocale, t } from '../core/i18n/i18n.svelte.ts';
import { serverWords } from '../core/i18n/server-words.ts';
import { plainMessage } from '../core/settings.ts';
import { toasts } from '../core/toasts.svelte.ts';
import { emptyForm, formBody, pickSite, type SiteChoice } from './api.ts';
import type { SourceView } from './types.ts';

// addSite saves the site as a Source and tests it at once, so one that can't be reached from here says so. Null when it wasn't saved.
export async function addSite(id: string): Promise<SourceView | null> {
	const form = emptyForm();
	form.format = 'site';
	pickSite(form, id);
	let saved: SourceView;
	try {
		saved = await api.post<SourceView>('/sources', formBody(form));
	} catch (err) {
		toasts.push(t('sources.suggest.failed'), 'fail', { body: plainMessage(err) });
		return null;
	}
	const title = t('settings.sources.saved', { name: saved.name });
	try {
		const r = await api.post<{ ok: boolean; text: string }>(`/sources/${saved.id}/test`);
		if (r.ok) toasts.push(title, 'ok');
		else toasts.push(title, 'fail', { body: serverWords(r.text) });
	} catch (err) {
		toasts.push(title, 'fail', { body: plainMessage(err) });
	}
	return saved;
}

// siteFacts is the small line under a name: what it serves, its language when not English, and an account when it needs one.
export function siteFacts(s: SiteChoice): string {
	const kinds: Record<string, string> = { movie: t('settings.sources.movies'), tv: t('settings.sources.tvShows'), music: t('settings.sources.music') };
	const out = [s.anime ? t('sources.suggest.anime') : s.kinds.map((k) => kinds[k]).join(' · ')];
	if (s.language) out.push(languageName(s.language));
	if (s.key) out.push(t('sources.suggest.account'));
	return out.join(' · ');
}

function languageName(code: string): string {
	try {
		return new Intl.DisplayNames([appLocale() ?? 'en'], { type: 'language' }).of(code) ?? code;
	} catch {
		return code;
	}
}
