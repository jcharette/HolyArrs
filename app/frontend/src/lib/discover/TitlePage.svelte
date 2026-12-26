<script lang="ts">
	import PluginCards from '#lib/ui/PluginCards.svelte';
	import { pluginPages, titleSections, withPluginActions, type PluginCard, type PluginPageEntry } from '#lib/ui/plugin-cards.ts';
	import { t, appLocale, lang as appLang } from '#lib/core/i18n/i18n.svelte.ts';
	import '#lib/ui/title-page.css';
	import { serverWords } from '#lib/core/i18n/server-words.ts';
	import { countryName, langName, statusWord } from './title-words.ts';
	import PageLoader from '#lib/ui/PageLoader.svelte';
	import TitleHero, { richMetadata, runtimeWords, type RichMeta } from '#lib/ui/TitleHero.svelte';
	import ActionButton from '#lib/ui/ActionButton.svelte';
	import Shelf from '#lib/ui/Shelf.svelte';
	import TitleRows from '#lib/ui/TitleRows.svelte';
	import FollowButton from '#lib/ui/FollowButton.svelte';
	import type { InfoDetails } from '#lib/ui/title-info.ts';
	import { ownedOnWords, tmdbArtName } from '#lib/ui/title-cards.ts';
	import { loadExtras, scoreName, type OutsideScore } from '#lib/ui/outside-ratings.ts';
	import { ratingPicks, shownRatings } from '#lib/ui/rating-picks.svelte.ts';
	import { awardWord, loadWikiFacts, type WikiAward } from '#lib/ui/wiki-facts.ts';
	import ActionMenu from '#lib/ui/ActionMenu.svelte';
	import PersonCircle from '#lib/ui/PersonCircle.svelte';
	import EmptyState from '#lib/ui/EmptyState.svelte';
	import LoadError from '#lib/ui/LoadError.svelte';
	import Sheet from '#lib/ui/Sheet.svelte';
	import { loadAskedBy, type AskedByAnswer } from '#lib/ui/asked-by.ts';
	import { audienceOf, titleStatus } from '#lib/ui/title-status.ts';
	import TitleScores from './TitleScores.svelte';
	import TitleTrailers from './TitleTrailers.svelte';
	import { createOwnedTitle } from './title-owned.svelte.ts';
	import { NoDownloaderNote } from '#lib/downloads/index.ts';
	import { WatchLinks } from '#lib/mediaservers/index.ts';
	import TitleLibrary from './TitleLibrary.svelte';
	import TitleTabs from '#lib/ui/TitleTabs.svelte';
	import TitleOwnedSheets from './TitleOwnedSheets.svelte';
	import { type NeverAddEntry, keptSeasons, completeSeasons, seasonsToAsk, QuickAsk, AddMovieDialog, AddShowDialog, AskShowDialog, AskMovieDialog, fourKReady, askQualities, copyMissing } from '#lib/requests/index.ts';
	import { seasonWords, SeasonFolds } from '#lib/shows/index.ts';
	import { detailPath, fourKOffer, isDetailKind, loadDetails, metadataDownText, metadataDownTitle, metadataHealth, remembered, type TitleDetails } from '#lib/metadata/index.ts';
	import type { GateDefaults } from '#lib/mediafiles/index.ts';
	import type { ShowSettings } from '#lib/shows/index.ts';
	import { savedDefaults } from '#lib/mediafiles/index.ts';
	import { goto, replaceState, snapshot } from '$app/navigation';
	import { page } from '$app/state';
	import { untrack } from 'svelte';
	import { theme as look, usePoster } from '#lib/accounts/index.ts';
	import { sized } from '#lib/core/tmdb-image.ts';
	import { to } from '#lib/core/paths.ts';
	import { api, message, ApiError } from '#lib/core/api.ts';
	import { session } from '#lib/core/session.svelte.ts';
	import { toasts } from '#lib/core/toasts.svelte.ts';
	import { refreshInbox } from '#lib/core/inbox.svelte.ts';
	import { preloadHero } from '#lib/core/tmdb-image.ts';
	import type { Ask, LibraryFolder, LookupMovie, PickRulesView, TitleView } from '#lib/core/types.ts';
	import type { LookupShow } from '#lib/core/types.ts';
	import { bytes, ago } from '#lib/core/format.ts';
	import { live } from '#lib/core/live.svelte.ts';
	import { date } from '#lib/core/format.ts';
	import type { MenuItem } from '#lib/ui/Menu.svelte';
	import HideSheet from './HideSheet.svelte';
	import CheckReleasesSheet from './CheckReleasesSheet.svelte';
	import { chosenToast } from '#lib/mediafiles/index.ts';
	import TitleInfoMenu from '#lib/ui/TitleInfoMenu.svelte';
	import type { Choice, ReleaseView } from '#lib/core/types.ts';
	import { hiddenPill, type Hide } from './hidden.ts';
	import { neverAddEntries } from './never-add.ts';
	import OneRowChips from './OneRowChips.svelte';
	import { createLibraryLanding } from '#lib/ui/library-landing.ts';
	const land = createLibraryLanding(() => own.landOnOpen);


	// The one title page for a movie or show, wherever it is opened from (/title/<kind>/<tmdb> and /library/<id> both render it). Not in the Library: Add (people who manage it) or Ask (members). In the Library: the same page with its Library tab.
	let { kind, tmdb, libraryId, backHref }: { kind: string; tmdb: string; libraryId?: number; backHref?: string } = $props();
	let details = $state<TitleDetails | null>(null);
	// Back from a person (or any page opened here) lands where the page was. Rows below the hero load late, so the scroll is restored as they arrive.
	snapshot<number>({
		capture: () => Math.round(scrollY),
		restore: (y) => {
			if (!y) return;
			const until = Date.now() + 4000;
			const put = () => {
				if (document.documentElement.scrollHeight >= y + innerHeight) return scrollTo({ top: y, behavior: 'instant' });
				if (Date.now() < until) requestAnimationFrame(put);
				else scrollTo({ top: y, behavior: 'instant' });
			};
			put();
			for (const ms of [300, 900]) setTimeout(() => Math.abs(scrollY - y) > 4 && document.documentElement.scrollHeight >= y + innerHeight && scrollTo({ top: y, behavior: 'instant' }), ms);
		}
	});
	let loading = $state(true);
	let error = $state('');
	let missing = $state(false);
	// A Kid account asked for a title above its age-rating limit (403).
	let blocked = $state(false);

	const own = createOwnedTitle();
	const manage = $derived(own.manage);
	const owned = $derived(own.owned);
	// "Accent from the poster": this title's poster colours the buttons and links while the page is open.
	$effect(() => {
		const src = look.posterAccent && details?.poster ? sized(details.poster, 'poster', 92) : '';
		if (!src) return;
		const img = new Image();
		img.crossOrigin = 'anonymous';
		img.onload = () => usePoster(img);
		img.src = src;
		return () => {
			img.onload = null;
			usePoster(null);
		};
	});
	const ownState = $derived(own.ownState);
	// A show with episodes still missing leads with the action, not its count.
	const getMissing = $derived(manage && ownState.kind === 'have' && !!own.owned?.show && own.owned.show.in_library < own.owned.show.episodes - (own.owned.show.not_out_yet ?? 0));
	const ownBadges = $derived(own.ownBadges);
	const ownTab = $derived(own.ownTab);
	const ownTabs = $derived(own.ownTabs);
	const ownedFailed = $derived(own.ownedFailed);
	const moreMenu = $derived(own.moreMenu);
	const mayReport = $derived(own.mayReport);
	// Hidden from browsing: owners and admins hide a title or its genre, and see the hides that cover it.
	const mayHide = $derived(session.can('users'));
	let hideOpen = $state(false);
	let people = $state<ReadonlyMap<number, string>>(new Map());
	let peopleAsked = false;
	function loadPeople() {
		if (peopleAsked || !mayHide) return;
		peopleAsked = true;
		api.get<{ users: { id: number; name: string }[] }>('/users').then(
			(r) => (people = new Map(r.users.map((u) => [u.id, u.name]))),
			() => (peopleAsked = false)
		);
	}
	// Fetched with the page so the Hide sheet opens with its For choice already there.
	$effect(() => {
		if (mayHide) loadPeople();
	});
	const hideItem = $derived<MenuItem>({ label: t('discover.hidden.menu'), icon: 'eyeOff', onselect: () => { loadPeople(); hideOpen = true; } });
	const ownMenu = $derived<MenuItem[]>(mayHide ? [...moreMenu, ...(moreMenu.length ? [{ kind: 'separator' as const }] : []), hideItem] : moreMenu);
	let actionPages = $state<PluginPageEntry[]>([]);
	void pluginPages().then((p) => (actionPages = p));
	const ownShown = $derived(manage || mayReport || mayHide);
	const titleMenu = $derived(owned && (details?.kind === 'movie' || details?.kind === 'show') ? withPluginActions(ownShown ? ownMenu : [], actionPages, details.kind, owned.id) : ownShown ? ownMenu : []);
	const hiddenShown = (d: TitleDetails) => mayHide && !!(d.hides?.length || d.hidden);
	function hidesChanged(next: Hide[]) {
		if (!details) return;
		details = { ...details, hides: next, hidden: next.some((h) => !h.user_id || h.user_id === session.s.id) };
	}
	// The short facts about the copy you have: quality, size, kept up to date.
	let rules = $state<PickRulesView[]>([]);
	let folders = $state<LibraryFolder[]>([]);
	// Who asked, for the hero byline.
	let askedBy = $state<AskedByAnswer>({ titles: {} });
	$effect(() => {
		const id = owned?.id;
		if (!id) return;
		loadAskedBy(api.get, [id]).then((x) => (askedBy = x), () => {});
	});
	const askers = $derived(owned ? (askedBy.titles[String(owned.id)]?.askers ?? []) : []);
	const mayAsk = $derived(session.can('ask') && !manage);
	// A media server holds it in a library counted as owned, though the Library does not.
	const ownedOn = $derived(!owned && details?.ownedOn?.length ? details.ownedOn[0] : undefined);
	const serverCopy = $derived(ownedOn ? details?.serverCopy : undefined);
	const upgrade = $derived(!!serverCopy?.upgrade);
	// A show in the Library can still be asked for the seasons it does not keep up to date.
	const kept = $derived(owned ? keptSeasons(owned) : []);
	const complete = $derived(owned ? completeSeasons(owned) : []);
	const askable = $derived(owned ? seasonsToAsk(details?.show?.seasons, [...kept, ...complete]) : []);
	// The 4K request button shows only when 4K quality is set up for movies.
	let fourKMovies = $state(false);
	// The movie lines I may ask for. When one of them is a quality the owner keeps as its own copy (a dub beside the original), one
	// Request button covers every quality, 4K included, and the separate 4K button stays away; a movie in the Library takes it
	// while a copy is missing. Without such a line the page keeps its Request 4K button.
	let movieLines = $state<{ id: string; extra: boolean }[]>([]);
	const oneButton = $derived(movieLines.some((l) => l.extra && l.id !== '4k'));
	// The show lines I may ask for that are kept as their own copy: a show in the Library can still be asked for in one it lacks.
	let showCopyLines = $state<{ id: string; extra: boolean }[]>([]);
	$effect(() => {
		if (!mayAsk) return;
		void fourKReady().then((r) => (fourKMovies = r.movie));
		void askQualities().then((q) => {
			movieLines = q.movie.map((l) => ({ id: l.id, extra: l.extra }));
			showCopyLines = q.show.filter((l) => l.extra).map((l) => ({ id: l.id, extra: true }));
		});
	});
	// Phones share one row between the 4K, Follow and Trailer buttons: the 4K caption shortens to "4K" so it is never cut to "Req…".
	// Choose a release does the same: a pill reading "Releases" on phones, where a round icon has no hover label.
	let phone = $state(false);
	$effect(() => {
		const mq = matchMedia('(max-width: 767px)');
		const set = () => (phone = mq.matches);
		set();
		mq.addEventListener('change', set);
		return () => mq.removeEventListener('change', set);
	});
	let gateDefault = $state('released');
	let showDefaults = $state<ShowSettings | null>(null);
	let addMovie: ReturnType<typeof AddMovieDialog> | undefined = $state();
	let addShow: ReturnType<typeof AddShowDialog> | undefined = $state();
	let askShow: ReturnType<typeof AskShowDialog> | undefined = $state();
	// Cast and Similar are one row each; See all opens the whole list.
	let allCast = $state(false);
	let askMovieDialog: ReturnType<typeof AskMovieDialog> | undefined = $state();
	let loadedSettings = false;
	async function load(k: string, id: string, quiet = false) {
		if (!isDetailKind(k) || !id) {
			missing = true;
			loading = false;
			return;
		}
		const first = remembered(k, id);
		// The hero backdrop starts loading before the details answer arrives.
		preloadHero(first?.backdrop);
		if (!quiet) {
			details = first ? { kind: k, tmdb: id, name: '', genres: [], cast: [], similar: [], ...first } : null;
			loading = true;
			error = '';
			missing = false;
			blocked = false;
		}
		// Opened from the Library: its record loads beside the details, not after them.
		if (libraryId && own.ownedFor !== libraryId) void own.loadOwned(libraryId);
		try {
			// The metadata answer draws the hero at once; the Library and ask facts follow.
			const d = await loadDetails(api.get, k, id, undefined, quiet ? undefined : (m) => {
				if (k !== kind || id !== tmdb) return;
				preloadHero(m.backdrop);
				details = { ...m, titleId: m.titleId ?? details?.titleId };
			}, undefined, libraryId);
			if (k !== kind || id !== tmdb) return;
			preloadHero(d?.backdrop);
			if (!d) {
				missing = !details;
				return;
			}
			details = d;
			const ownId = d.titleId ?? libraryId;
			if (!ownId) {
				own.owned = null;
				own.ownedFor = 0;
			} else if (own.ownedFor !== ownId) {
				own.owned = null;
				void own.loadOwned(ownId);
			}
		} catch (e) {
			// A quiet retry that fails keeps the page as it is.
			if (quiet) return;
			if (e instanceof ApiError && e.status === 403) {
				blocked = true;
				details = null;
			} else error = message(e);
		} finally {
			loading = false;
		}
	}
	// A Library page built without the metadata server fills in cast, similar titles and scores after the app's own health check (every 10 s while down) finds it back. No timer of its own.
	// Only a new check counts, so a title the server still cannot answer is asked once per check, never in a loop.
	let refillAt = 0;
	$effect(() => {
		const at = metadataHealth.checked;
		if (!at || at === refillAt || !metadataHealth.up) return;
		const k = sameKind, id = sameTmdb;
		untrack(() => {
			if (!details?.partial) return;
			refillAt = at;
			void load(k, id, true);
		});
	});
	// Load only when the title itself changes. A live update hands over the same kind and TMDB id, and reloading then would drop open sheets and scroll.
	let loadedKey = '';
	$effect(() => {
		const k = kind, id = tmdb;
		if (`${k}/${id}` === loadedKey) return;
		loadedKey = `${k}/${id}`;
		untrack(() => {
			void load(k, id);
			allCast = false;
		});
	});
	// The Library folders and Pick rules the add sheets offer; a failed load shows in the sheet with Try again.
	let choicesLoaded = $state(false);
	let choicesFailed = $state(false);
	function loadAddChoices() {
		choicesFailed = false;
		Promise.all([
			api.get<{ library_folders: LibraryFolder[] }>('/library-folders').then((r) => (folders = r.library_folders)),
			api.get<{ pick_rules: PickRulesView[] }>('/pick-rules').then((r) => (rules = r.pick_rules))
		]).then(
			() => (choicesLoaded = true),
			() => ((choicesFailed = true), (choicesLoaded = true))
		);
	}
	$effect(() => {
		if (!manage || loadedSettings) return;
		loadedSettings = true;
		loadAddChoices();
		api.get<GateDefaults>('/settings/release-gate').then((r) => (gateDefault = r.release_gate)).catch(() => {});
		api.get<ShowSettings>('/settings/shows').then((r) => (showDefaults = r)).catch(() => {});
		// The add dialogs wait for the saved defaults, fetched once per visit.
		savedDefaults.forget();
		void savedDefaults.load();
	});
	// Check releases: the release picked before the movie was added; it is sent once the add sheet has added it.
	let checkOpen = $state(false);
	// Not in the Library yet: the release list sits in More, next to Hide, so the hero keeps two buttons.
	const checkItem = $derived.by((): MenuItem | null => {
		const d = details;
		if (!manage || !d || d.neverAdd) return null;
		if (d.kind === 'movie' && d.movie) return { label: t('discover.titleOwned.checkReleases'), icon: 'list', onselect: () => (checkOpen = true) };
		if (d.kind === 'show' && d.show) return { label: t('discover.titleOwned.checkReleases'), icon: 'list', onselect: () => addShow?.open(d.show as LookupShow, { choose: true }) };
		return null;
	});
	const notOwnedMenu = $derived<MenuItem[]>([...(checkItem ? [checkItem] : []), ...(checkItem && mayHide ? [{ kind: 'separator' as const }] : []), ...(mayHide ? [hideItem] : [])]);
	let checked: { checkId: number; release: ReleaseView } | null = null;
	function checkPicked(r: ReleaseView, rulesId: number, checkId: number) {
		checked = { checkId, release: r };
		addMovie?.open(details?.movie as LookupMovie, { choose: true, rulesId });
	}
	async function added(title: TitleView, choose = false) {
		toasts.push(t('discover.titlePage.added2', { name: title.name }), 'ok', { href: `/library/${title.id}` });
		const pick = choose ? checked : null;
		checked = null;
		if (pick) {
			// Send the checked release; if that fails, the release list on the Library page offers the rest.
			try {
				chosenToast(await api.post<Choice>(`/releases/check/${pick.checkId}/pick`, { release_id: pick.release.id, title_id: title.id, force: pick.release.needs_force }));
				return void goto(to(`/library/${title.id}`));
			} catch (e) {
				toasts.push(t('mediafiles.releaseSheet.sendFailed'), 'fail', { body: message(e) });
				await api.post(`/titles/${title.id}/search`, { choose: false }).catch(() => {});
				return void goto(to(`/library/${title.id}?pick`));
			}
		}
		// A show is searched by season or episode: open its seasons, each with Choose a release, and search nothing yet.
		if (choose && title.kind === 'show') return void goto(to(`/library/${title.id}?tab=library`));
		// Choose a release: start the pick-it-yourself search, then open the release list on the Library page.
		if (choose) await api.post(`/titles/${title.id}/search`, { choose: false }).catch((e) => toasts.push(t('mediafiles.title.startFailed'), 'fail', { body: message(e) }));
		void goto(to(`/library/${title.id}${choose ? '?pick' : ''}`));
	}
	/** Takes this title off the Never-add list, so it can be added, requested and listed again. */
	let allowing = $state(false);
	async function allowAgain(d: TitleDetails) {
		allowing = true;
		try {
			const { never_add } = await api.get<{ never_add: NeverAddEntry[] }>('/never-add');
			// Owned: the Library title's ids too, so an entry brought over from an old app (TVDB or IMDb only) is found.
			const hits = neverAddEntries(never_add, d.kind, { ...(owned?.ids ?? {}), tmdb: d.tmdb });
			// None left (taken off elsewhere meanwhile): the title is allowed either way.
			for (const n of hits) await api.del(`/never-add/${n.id}`);
			if (details) details = { ...details, neverAdd: false };
			toasts.push(t('settings.outsideLists.allowedAgain', { name: d.name }), 'ok');
		} catch (err) {
			toasts.push(t('settings.outsideLists.updateFailed'), 'fail', { body: message(err) });
		} finally {
			allowing = false;
		}
	}
	/** Add all put this page's own movie in the Library: the page shows it as owned, without leaving. */
	function ownAdded(id: number) {
		if (details) details = { ...details, titleId: id };
		if (own.ownedFor !== id) void own.loadOwned(id);
	}
	function movieAsked(r: { ask: Ask; joined: boolean; already: boolean }) {
		const brief = { id: r.ask.id, state: r.ask.state, state_label: r.ask.state_label, mine: true, people: r.ask.people.length };
		if (details) details = r.ask.four_k ? { ...details, ask4k: brief } : { ...details, ask: brief };
		if (r.ask.four_k) toasts.push(t('discover.titlePage.requested4k', { name: r.ask.name }), 'ok', { body: r.joined ? t('discover.titlePage.onRequestToo') : t('discover.titlePage.waitingForApproval') });
		else if (r.ask.state === 'approved') toasts.push(t('discover.titlePage.approved', { name: r.ask.name }), 'ok', { body: t('discover.titlePage.searchingForRelease') });
		else if (r.joined) toasts.push(t('discover.titlePage.alreadyRequested', { name: r.ask.name }), 'ok', { body: t('discover.titlePage.onRequestToo') });
		else toasts.push(t('discover.titlePage.requested', { name: r.ask.name }), 'ok', { body: t('discover.titlePage.waitingForApproval') });
		void refreshInbox();
	}
	function showAsked(s: LookupShow, r: { ask: Ask; joined: boolean; already: boolean }) {
		if (details) details = { ...details, ask: { id: r.ask.id, state: r.ask.state, state_label: r.ask.state_label, mine: true, people: r.ask.people.length, seasons: r.ask.seasons } };
		const what = `${r.ask.name} (${seasonWords(r.ask.seasons)})`;
		if (r.ask.state === 'approved') toasts.push(t('discover.titlePage.approved', { name: what }), 'ok', { body: t('discover.titlePage.searchingForRelease') });
		else if (r.joined) toasts.push(t('discover.titlePage.alreadyRequested', { name: what }), 'ok', { body: t('discover.titlePage.onRequestToo') });
		else toasts.push(t('discover.titlePage.requested', { name: what }), 'ok', { body: t('discover.titlePage.waitingForApproval') });
		void refreshInbox();
	}
	const kindWord = $derived(kind === 'show' ? t('discover.titlePage.tvShows') : kind === 'movie' ? t('discover.titlePage.movies') : t('discover.titlePage.notFound'));
	// Other apps and old links say "tv" or "series" for a show and "film" for a movie; go to the one address this page uses.
	const KIND_ALIASES: Record<string, string> = { tv: 'show', series: 'show', shows: 'show', film: 'movie', movies: 'movie' };
	$effect(() => {
		const alias = KIND_ALIASES[kind.toLowerCase()];
		if (alias && typeof location !== 'undefined') void goto(location.pathname.replace(`/title/${kind}/`, `/title/${alias}/`) + location.search, { replaceState: true });
	});
	// The kind and TMDB id as values. The Library page passes them as expressions over its own copy of the title, which a
	// live update replaces; read directly, the effects below would empty the logo, scores and awards and fetch them again
	// for the same title, and the logo blinks out for a frame.
	const sameKind = $derived(kind);
	const sameTmdb = $derived(tmdb);
	// The logo and age rating, when the metadata endpoint has them (cached, shared with loadDetails).
	let rich = $state<RichMeta | null>(null);
	$effect(() => {
		const k = sameKind, id = sameTmdb;
		rich = null;
		if (!isDetailKind(k) || !id) return;
		let live = true;
		void richMetadata(api.get, k, id).then((m) => live && (rich = m));
		return () => (live = false);
	});
	// One status vocabulary (title-status.ts) for the ask on this title.
	const heroPill = (d: TitleDetails) => titleStatus({ ask: d.ask?.state, mine: d.ask?.mine, neverAdd: d.neverAdd, titleKind: d.kind }, audienceOf(session.can));
	const scoreOf = (r?: string) => (r && /\/\s*10$/.test(r) ? Number.parseFloat(r) : undefined);
	const certOf = (r?: string) => (r && !/\/\s*10$/.test(r) ? r : undefined);
	// The details answer read by the rows (seasons for a show).
	let info = $state<InfoDetails | null>(null);
	const seasons = $derived(info?.seasons ?? []);
	const regular = $derived(seasons.filter((s) => s.number > 0).length);
	const networkOf = (d: TitleDetails) => d.network ?? d.show?.network ?? '';
	// The hero says what it is (year, length or seasons, genres, age rating, scores); the details under the story say only what the hero does not.
	const personHref = (id?: string) => (id ? to(`/people/${id.replace(/^tmdb:/, '')}`) : undefined);
	// Crew rows carry the role code; actors carry their character's name.
	const crewWord = (role?: string) => (role === 'creator' ? t('discover.titlePage.role.creator') : role === 'director' ? t('discover.titlePage.role.director') : role);
	/** The director (movies) or creators (shows). */
	const makers = $derived((info?.crew ?? []).filter((p) => p.role === (kind === 'show' ? 'creator' : 'director')));
	const madeBy = $derived(kind === 'show' ? t('discover.titlePage.createdBy') : t('discover.titlePage.directedBy'));
	const stars = $derived((details?.cast ?? []).slice(0, 3).map((p) => ({ name: p.name, id: p.id })));
	const heroFacts = (d: TitleDetails) =>
		[d.year ? String(d.year) : '', d.kind === 'show' && regular ? t(regular === 1 ? 'home.season' : 'home.seasons', { n: regular }) : d.kind === 'movie' ? runtimeWords(d.runtime) : '', ...d.genres.slice(0, d.kind === 'show' ? 2 : 3).map((g) => serverWords(g))].filter(Boolean);
	const lang = $derived(langName(info?.originalLanguage));
	const countries = $derived((info?.originCountry ?? []).map(countryName));
	const network = $derived(details ? networkOf(details) : '');
	// The scores sit under the story, not in the hero.
	let outside = $state<OutsideScore[]>([]);
	$effect(() => {
		const k = sameKind, id = sameTmdb;
		outside = [];
		if (!isDetailKind(k) || !id) return;
		let live = true;
		void loadExtras(api.get, k, id).then((x) => live && (outside = x.scores));
		return () => (live = false);
	});
	// Only the ratings this browser picked (Settings > Appearance).
	const picked = $derived(shownRatings(outside, rich?.score ?? scoreOf(details?.rating), ratingPicks.list, !ratingPicks.custom));
	const hasScores = $derived(picked.scores.length > 0 || !!picked.tmdb);
	// The second row of facts: dates, where the title stands, studio, money, awards, original title.
	const fmtDay = (d?: string) => (d ? new Date(`${d}T00:00:00Z`).toLocaleDateString(appLocale(), { month: 'short', day: 'numeric', year: 'numeric', timeZone: 'UTC' }) : '');
	const money = (n?: number) => (n ? new Intl.NumberFormat(appLocale('en-US'), { style: 'currency', currency: 'USD', notation: 'compact', maximumFractionDigits: 1 }).format(n) : '');
	// Award badges ("3 Oscars"), in the hero or under it with the facts line.
	let awards = $state<WikiAward[]>([]);
	let awardBadges = $state<string[]>([]);
	$effect(() => {
		const k = sameKind, id = sameTmdb;
		awards = [];
		awardBadges = [];
		if (!isDetailKind(k) || !id) return;
		let live = true;
		void loadWikiFacts(api.get, k, id).then((f) => live && ((awards = f.awards), (awardBadges = f.badges.slice(0, 2))));
		return () => (live = false);
	});
	const topScores = $derived(picked.scores);
	const topTmdb = $derived(picked.tmdb);
	const tags = $derived((info?.keywords ?? []).slice(0, 12));
	// The reader's own country's rating first (Spain's "7", not "PG"), then the US one.
	const cert = $derived(details ? (details.ratings?.[appLang.value] ?? rich?.certification ?? certOf(details.rating) ?? '') : '');
	// About band: every score this title has (first is the big one), the award count, and three fact columns.
	const allScores = $derived.by(() => {
		const out: { name: string; value: string; votes: string }[] = [];
		// Every score on one scale (out of 10, one decimal) so rows line up and compare at a glance.
		const ten = (v: number, max: number) => ((Math.round((v / max) * 100) / 10).toFixed(1));
		for (const o of outside) out.push({ name: scoreName(o.source), value: ten(o.value, o.max), votes: o.votes ? o.votes.toLocaleString(appLocale()) : '' });
		const t = rich?.score ?? scoreOf(details?.rating);
		if (t) out.push({ name: 'TMDB', value: ten(t, 10), votes: '' });
		return out;
	});
	const awardWins = $derived(awards.filter((a) => a.won).length);
	const atvCols = $derived.by(() => {
		if (!details) return [];
		const d = details;
		const i = info;
		const row = (label: string, value: string | number | undefined | null) => (value ? [{ label, value: String(value) }] : []);
		const ended = i?.status === 'Ended' || i?.status === 'Canceled';
		const eps = seasons.filter((x) => x.number > 0).reduce((n, x) => n + (x.episodes ?? 0), 0);
		const information = [
			...row(network ? t('discover.titlePage.network') : i?.studios.length ? t('discover.titlePage.studio') : '', network || i?.studios.slice(0, 2).join(', ')),
			...row(d.kind === 'show' ? t('discover.titlePage.aired') : t('discover.titlePage.released'), d.kind === 'show' ? (i?.dates.firstAir ? `${i.dates.firstAir.slice(0, 4)}–${ended && i.dates.lastAir ? i.dates.lastAir.slice(0, 4) : t('discover.titlePage.now')}` : d.year) : i?.dates.theaters ? fmtDay(i.dates.theaters) : d.year),
			...row(d.kind === 'show' ? t('discover.titlePage.seasons') : t('discover.titlePage.runTime'), d.kind === 'show' ? (regular ? t('discover.titlePage.seasonsEpisodes', { regular, eps }) : '') : runtimeWords(d.runtime)),
			...row(t('discover.titlePage.rated'), cert),
			...row(t('discover.titlePage.status'), d.kind === 'show' ? statusWord(i?.status) || i?.status : ''),
			...row(countries.length > 1 ? t('discover.titlePage.regionsOfOrigin') : t('discover.titlePage.regionOfOrigin'), countries.join(', '))
		].filter((r) => r.label);
		const languages = [
			...row(t('discover.titlePage.originalLanguage'), lang),
			...row(t('discover.titlePage.spokenLanguages'), (i?.spokenLanguages.length ?? 0) > 1 ? i?.spokenLanguages.join(', ') : ''),
			...row(t('discover.titlePage.originalTitle'), i?.originalTitle),
			// The other names searches and file matching also use.
			...row(t('discover.titlePage.otherNames'), (owned?.other_names ?? []).filter((n) => n !== i?.originalTitle && n !== d.name).slice(0, 5).join(' · '))
		];
		const release = [
			...row(t('discover.titlePage.digital'), i?.dates.digital ? fmtDay(i.dates.digital) : ''),
			...row(t('discover.titlePage.onDisc'), i?.dates.physical ? fmtDay(i.dates.physical) : ''),
			...row(t('discover.titlePage.nextEpisode'), i?.nextEpisode ? `${fmtDay(i.nextEpisode.airDate)} · S${i.nextEpisode.season} E${i.nextEpisode.episode}` : ''),
			...row(t('discover.titlePage.budget'), money(i?.budget)),
			...row(t('discover.titlePage.boxOffice'), money(i?.revenue))
		];
		return [
			{ title: t('discover.titlePage.information'), rows: information },
			{ title: t('discover.titlePage.languages'), rows: languages },
			{ title: d.kind === 'show' ? t('discover.titlePage.schedule') : t('discover.titlePage.releaseBoxOffice'), rows: release }
		].filter((c) => c.rows.length);
	});
	const outLinks = $derived.by(() => {
		if (!details) return [];
		const d = details;
		const ids = (d.kind === 'movie' ? d.movie?.ids : d.show?.ids) as Record<string, string | undefined> | undefined;
		return [
			ids?.imdb ? { name: 'IMDb', href: `https://www.imdb.com/title/${ids.imdb}/` } : null,
			{ name: 'TMDB', href: `https://www.themoviedb.org/${d.kind === 'show' ? 'tv' : 'movie'}/${d.tmdb}` },
			{ name: 'Trakt', href: `https://trakt.tv/search/tmdb/${d.tmdb}?id_type=${d.kind}` },
			d.kind === 'movie' ? { name: 'Letterboxd', href: `https://letterboxd.com/tmdb/${d.tmdb}/` } : null
		].filter((x): x is { name: string; href: string } => !!x);
	});
	const crumbs = $derived(details ? [{ href: to('/explore'), label: t('discover.titlePage.explore') }, { href: to(detailPath(details.kind, details.tmdb)), label: details.year ? `${details.name} (${details.year})` : details.name }] : []);
	// The breadcrumb's parent for a page opened fresh is the title's section (Movies or TV shows). From the Library grid it goes back to the grid with its filters (backHref).
	const sectionCrumb = $derived(details?.kind === 'show' ? { label: t('discover.titlePage.tvShows'), href: backHref ?? to('/library?kind=show') } : { label: t('discover.titlePage.movies'), href: backHref ?? to('/library?kind=movie') });
	// Title page sections from running plugins, for titles in the Library: plain data drawn here.
	let pluginSections = $state<PluginCard[]>([]);
	$effect(() => {
		const id = owned?.id;
		pluginSections = [];
		if (id) void titleSections(id).then((c) => (pluginSections = c));
	});
</script>

<svelte:head><title>{details?.name ? `${details.name} · HolyArrs` : `${kindWord} · HolyArrs`}</title></svelte:head>

{#if blocked}
	<EmptyState icon="shield" title={t('discover.titlePage.thisTitleIsNot')} action={{ label: t('discover.titlePage.backToExplore'), href: to('/explore') }} />
{:else if missing}
	<EmptyState icon="search" title={t('discover.titlePage.weCouldNotFind')} text={t('discover.titlePage.itMayHaveBeen')} action={{ label: t('discover.titlePage.search'), href: to('/search') }} />
{:else if error && !details}
	<LoadError hasData={false} message={t('discover.titlePage.couldNotLoadThis', { error })} onretry={() => void load(kind, tmdb)} />
{:else}
<PageLoader loading={!details || !details.name} label={t('discover.titlePage.loadingTheTitle')} onretry={() => void load(kind, tmdb)}>
{#if details}
	{@const d = details}
	<article class="tp" data-testid="title-detail">
		<TitleHero
			trailerFirst={!owned && manage && !d.neverAdd}
			title={owned?.custom_name ? owned.name : d.name}
			originalName={owned?.custom_name ? owned.provider_name : undefined}
			kind={d.kind}
			tmdb={d.tmdb}
			poster={d.poster}
			backdrop={d.backdrop}
			backdrops={rich?.backdrops}
			logo={rich?.logo}
			crumbIcon={d.kind === 'show' ? 'tv' : 'compass'}
			breadcrumb={isDetailKind(kind) ? [sectionCrumb, ...crumbs.slice(1)] : []}
			meta={heroFacts(d)}
			showFacts={false}
			ratings={false}
			tagline={info?.tagline}
			certification={cert || undefined}
			score={rich?.score ?? scoreOf(d.rating)}
			status={hiddenShown(d) ? 'turned_down' : ownedOn ? 'in_library' : d.neverAdd || d.ask ? heroPill(d).kind : undefined}
			statusLabel={hiddenShown(d) ? hiddenPill(d.hides ?? [], people) : ownedOn ? ownedOnWords(ownedOn) : d.neverAdd || d.ask ? heroPill(d).label : undefined}
			vtName={tmdbArtName(d.kind, d.tmdb)}
		>
			{#snippet byline()}{#if ownedOn && serverCopy}<span data-testid="server-copy">{t('discover.titlePage.serverQuality', { server: ownedOn, quality: serverCopy.quality })}</span>{/if}{/snippet}
			{#snippet actions()}
				{#if owned}
					<ActionButton icon={getMissing ? 'search' : ownState.kind === 'have' ? 'check' : ownState.kind === 'failed' ? 'refresh' : ownState.kind === 'downloading' ? 'download' : 'search'} label={ownState.label} caption={getMissing ? t('discover.titlePage.getMissing') : ownState.kind === 'failed' && manage ? t('discover.titlePage.retry') : ownState.kind === 'missing' && manage ? t('discover.titlePage.searchNow') : ownState.label} primary={ownState.kind !== 'have' || getMissing} onclick={() => (manage && (getMissing || ownState.kind === 'failed' || ownState.kind === 'missing') ? own.ownRun('search') : own.setTab('library'))} data-testid="hero-library" />
					{#if manage && ownState.kind !== 'missing'}<WatchLinks titleId={owned.id} />{/if}
					{#if own.held.length}<ActionButton icon="star" pill label={t('mediafiles.heldBetter.title')} caption={t('mediafiles.filter.better')} onclick={() => (own.heldOpen = true)} data-testid="hero-better-copy" />{/if}
					<TitleInfoMenu titleId={owned.id} {askers} items={titleMenu} search={ownState.kind !== 'have' && ownState.kind !== 'downloading'} label={t('discover.titlePage.moreActions')} caption={t('discover.titlePage.more')} />
					{#if mayAsk}{#if oneButton}{@render askCopyButton(d)}{:else}{@render ask4kButton(d)}{/if}{/if}
					{#if manage && d.neverAdd && (d.kind === 'movie' || d.kind === 'show')}
						<ActionButton icon="check" pill label={t('discover.titlePage.allowAgainLabel', { name: d.name })} caption={t('discover.titlePage.allowAgain')} disabled={allowing} onclick={() => allowAgain(d)} data-testid="hero-allow-again" />
					{/if}
					{#if mayAsk && d.kind === 'show' && d.show && !d.neverAdd && (askable.length > 0 || copyMissing(showCopyLines, d.copies ?? []))}
						<ActionButton icon="wish" pill label={t('discover.titlePage.askFor', { name: d.name })} caption={t('discover.titlePage.request')} onclick={() => askShow?.open(d.show as LookupShow, kept, complete)} data-testid="hero-ask-seasons" />
					{/if}
				{:else if manage && !d.neverAdd}
					{#if d.kind === 'movie' && d.movie}
						<ActionButton icon="plus" label={upgrade ? t('discover.titlePage.getBetterCopyOf', { name: d.name }) : t('discover.titlePage.addToTheLibrary', { name: d.name })} caption={upgrade ? t('discover.titlePage.betterCopy') : t('discover.titlePage.addToLibrary')} onclick={() => addMovie?.open(d.movie as LookupMovie, { upgrade })} />
					{:else if d.kind === 'show' && d.show}
						<ActionButton icon="plus" label={upgrade ? t('discover.titlePage.getBetterCopyOf', { name: d.name }) : t('discover.titlePage.addToTheLibrary', { name: d.name })} caption={upgrade ? t('discover.titlePage.betterCopy') : t('discover.titlePage.addToLibrary')} onclick={() => addShow?.open(d.show as LookupShow, { upgrade })} />
					{/if}
				{:else if manage && d.neverAdd && (d.kind === 'movie' || d.kind === 'show')}
					<ActionButton icon="check" label={t('discover.titlePage.allowAgainLabel', { name: d.name })} caption={t('discover.titlePage.allowAgain')} primary disabled={allowing} onclick={() => allowAgain(d)} data-testid="hero-allow-again" />
				{:else if mayAsk && !d.neverAdd && !(ownedOn && d.kind === 'movie')}
					{#if d.kind === 'movie'}
						<ActionButton icon="wish" label={d.ask ? t('discover.titlePage.askForToo', { name: d.name }) : t('discover.titlePage.askFor', { name: d.name })} caption={d.ask?.mine ? t('discover.titlePage.requestedCaption') : d.ask ? t('discover.titlePage.requestToo') : t('discover.titlePage.request')} primary disabled={!!d.ask?.mine} onclick={() => askMovieDialog?.open({ tmdb: d.tmdb, name: d.name, year: d.year, ask: d.ask, ask4k: d.ask4k, has4k: d.has4k, copies: d.copies, lineAsks: d.lineAsks })} />
						{#if !oneButton}{@render ask4kButton(d)}{/if}
					{:else if d.show}
						<ActionButton icon="wish" label={d.ask ? t('discover.titlePage.askForToo', { name: d.name }) : t('discover.titlePage.askFor', { name: d.name })} caption={d.ask ? t('discover.titlePage.requestToo') : t('discover.titlePage.request')} primary onclick={() => askShow?.open(d.show as LookupShow)} />
					{/if}
				{/if}
				{#if d.kind === 'show' || d.kind === 'movie'}<FollowButton titleId={owned?.id} tmdb={d.tmdb} kind={d.kind} />{/if}
				{#if !owned && notOwnedMenu.length}<ActionMenu label={t('discover.titlePage.moreActions')} caption={t('discover.titlePage.more')} icon="more" items={notOwnedMenu} />{/if}
			{/snippet}
		</TitleHero>

		{#snippet askCopyButton(td: TitleDetails)}
			{#if td.kind === 'movie' && !td.neverAdd && (td.titleId ?? owned?.id) && td.copies && copyMissing(movieLines, td.copies)}
				<ActionButton icon="wish" pill label={t('discover.titlePage.askFor', { name: td.name })} caption={t('discover.titlePage.request')} onclick={() => askMovieDialog?.open({ tmdb: td.tmdb, name: td.name, year: td.year, ask: td.ask, ask4k: td.ask4k, inLibrary: true, has4k: td.has4k, copies: td.copies, lineAsks: td.lineAsks })} data-testid="hero-ask-copy" />
			{/if}
		{/snippet}
		{#snippet ask4kButton(td: TitleDetails)}
			{@const offer = fourKMovies ? fourKOffer({ ...td, titleId: td.titleId ?? owned?.id }) : null}
			{#if offer}
				<ActionButton icon="wish" pill label={offer === 'asked' ? t('discover.titlePage.askedFor4k', { name: td.name }) : t('discover.titlePage.askFor4k', { name: td.name })} caption={phone ? '4K' : offer === 'asked' ? t('discover.titlePage.requested4kCaption') : t('discover.titlePage.request4k')} disabled={offer === 'asked'} onclick={() => askMovieDialog?.open({ tmdb: td.tmdb, name: td.name, year: td.year, ask: td.ask, ask4k: td.ask4k, fourKOnly: true, inLibrary: !!(td.titleId ?? owned?.id), has4k: td.has4k, copies: td.copies, lineAsks: td.lineAsks })} data-testid="hero-ask-4k" />
			{/if}
		{/snippet}
		{#snippet castRow()}
			{#if d.cast.length}
				<Shelf title={t('discover.titlePage.castAndCrew')} item="112px" anchor="title-cast" whole onseeall={() => (allCast = true)}>
					{#each d.cast.slice(0, 12) as p, i (p.name + i)}
						<PersonCircle name={p.name} role={crewWord(p.role)} image={p.image} href={personHref(p.id)} />
					{/each}
				</Shelf>
			{/if}
		{/snippet}
		{#snippet names(list: { name: string; id?: string }[], max: number)}
			{#each list.slice(0, max) as p, i (p.name + i)}{#if i}{', '}{/if}{#if personHref(p.id)}<a href={personHref(p.id)}>{p.name}</a>{:else}{p.name}{/if}{/each}
		{/snippet}
		{#snippet story()}
			{#if d.overview}<p class="lead" data-testid="title-story" dir="auto">{d.overview}</p>{/if}
		{/snippet}
		{#snippet trailers()}
			<TitleTrailers kind={d.kind} tmdb={d.tmdb} title={d.name} videos={rich?.videos ?? []} art={[d.backdrop, ...(rich?.backdrops ?? [])]} />
		{/snippet}

		{#snippet factsLine()}
			{@const parts = heroFacts(d).slice(0, heroFacts(d).length - d.genres.slice(0, d.kind === 'show' ? 2 : 3).length)}
			<div class="calm-meta">
				{#each parts as f, i (i)}<span class="it">{#if i}<span class="sep" aria-hidden="true">·</span>{/if}<span>{f}</span></span>{/each}
				{#if cert}<span class="it"><span class="sep" aria-hidden="true">·</span><span class="fb cert">{cert}</span></span>{/if}
				{#if topScores.length || topTmdb}<a class="top-scores" href="#ratings" title={t('discover.titlePage.allRatings')}><TitleScores scores={topScores} tmdb={topTmdb} variant="mono" /></a>{/if}
			</div>
		{/snippet}
		{#snippet linkLine()}
			{#if outLinks.length}<ul class="tagchips out-links" data-testid="title-links">{#each outLinks as l (l.name)}<li><a href={l.href} target="_blank" rel="noopener noreferrer">{l.name} ↗</a></li>{/each}</ul>{/if}
		{/snippet}
		{#snippet tagLine()}
			{#if tags.length}<div class="tagrow"><OneRowChips items={tags} testid="title-tags" /></div>{/if}
		{/snippet}
		{#if d.partial}<p class="details-offline" data-testid="details-offline" role="status"><strong>{metadataDownTitle()}</strong> {metadataDownText()}</p>{/if}
		{#if !owned && ownedFailed && libraryId}
			<LoadError hasData={false} message={t('discover.titlePage.couldNotLoadThis2')} onretry={() => libraryId && void own.loadOwned(libraryId)} />
		{/if}
		{#if owned}
			<TitleTabs tabs={ownTabs} value={ownTab} onchange={(v) => own.setTab(v)} fallback={own.defaultTab} landing={land} />
			<NoDownloaderNote kind={owned.no_downloader} {manage} />
			<TitleLibrary {own} {folders} {rules} />
			<TitleOwnedSheets {own} />
		{/if}
		{#if !(owned && ownTab !== 'overview')}
		<div class="side" data-testid="title-side">
			<div class="d-left">{@render factsLine()}{@render linkLine()}{@render story()}{@render tagLine()}</div>
			<dl class="side-credits">
				{#if makers.length}<div><dt>{madeBy}</dt><dd>{@render names(makers, 2)}</dd></div>{/if}
				{#if stars.length}<div><dt>{t('discover.titlePage.starring')}</dt><dd>{@render names(stars, 3)}</dd></div>{/if}
				{#if d.genres.length}<div><dt>{t('discover.titlePage.genres')}</dt><dd>{d.genres.slice(0, 3).map((g) => serverWords(g)).join(', ')}</dd></div>{/if}
				{#if info?.contentNotes.length}<div data-testid="title-content-notes"><dt>{t('discover.titlePage.contains')}</dt><dd>{info.contentNotes.join(', ')}</dd></div>{/if}
				{#if network}<div><dt>{t('discover.titlePage.network')}</dt><dd>{network}</dd></div>
				{:else if info?.studios.length}<div><dt>{t('discover.titlePage.studio')}</dt><dd>{info.studios[0]}</dd></div>{/if}
			</dl>
		</div>
		{@render trailers()}
		{#if d.kind === 'show'}<SeasonFolds tmdb={d.tmdb} {seasons} fallback={d.backdrop} />{/if}
		{@render castRow()}
		<PluginCards cards={pluginSections} testid="title-plugin-sections" />
		<TitleRows kind={d.kind} tmdb={d.tmdb} bind:info band={false} quickAsk={QuickAsk} ownAsk={d.kind === 'movie' && d.ask?.mine ? d.ask.state : undefined} onasked={(a) => { if (details && !a.four_k) details = { ...details, ask: { id: a.id, state: a.state, state_label: a.state_label, mine: true, people: a.people.length } }; }} onadded={ownAdded} />
			<!-- About band: a lighter strip to the page edges, a row of cards (the title, every score, awards), three columns of label and value facts, then links out. -->
			<section class="atv" data-testid="title-ledger">
				<h2 class="atv-h">{t('discover.titlePage.about')}</h2>
				<div class="atv-cards">
					{#if owned}
						<article class="atv-card" data-testid="own-file-card">
							<h3>{ownState.label}</h3>
							<dl class="atv-rows">
								{#if ownBadges.length}<div><dt>{t('discover.titlePage.quality')}</dt><dd>{ownBadges.join(' · ')}</dd></div>{/if}
								{#if owned.size_bytes}<div><dt>{t('discover.titlePage.size')}</dt><dd>{bytes(owned.size_bytes)}</dd></div>{/if}
								{#if owned.added_at}<div><dt>{t('discover.titlePage.added')}</dt><dd>{ago(owned.added_at)}</dd></div>{/if}
								<div><dt>{t('discover.titlePage.keptUpToDate')}</dt><dd>{owned.keep_up_to_date ? t('discover.titlePage.yes') : t('discover.titlePage.no')}</dd></div>
							</dl>
						</article>
					{:else}
					<article class="atv-card">
						<h3>{d.name}</h3>
						<p class="atv-cap">{d.genres.slice(0, 2).map((g) => serverWords(g)).join(', ') || (d.kind === 'show' ? t('discover.titlePage.tvShow') : t('discover.titlePage.movie'))}</p>
						{#if d.overview}<p class="atv-text clamp">{d.overview}</p>{/if}
					</article>
					{/if}
					{#if allScores.length}
						<article class="atv-card">
							<h3 id="ratings">{t('discover.titlePage.ratings')}</h3>
							<div class="atv-scores" ><TitleScores scores={outside} tmdb={rich?.score ?? scoreOf(d.rating)} variant="list" outOf10 /></div>
						</article>
					{/if}
					{#if awards.length}
						<article class="atv-card">
							<h3>{awardBadges[0] ? awardWord(awardBadges[0]) : t('discover.titlePage.winsCount', { n: awardWins })}</h3>
								<dl class="atv-rows">
									<div><dt>{t('discover.titlePage.wins')}</dt><dd>{awardWins}</dd></div>
									<div><dt>{t('discover.titlePage.nominations')}</dt><dd>{awards.length - awardWins}</dd></div>
								</dl>
						</article>
					{/if}
				</div>
				<h3 class="atv-h3">{t('discover.titlePage.information')}</h3>
				<dl class="atv-grid">{#each atvCols.flatMap((c) => c.rows) as r (r.label)}<div><dt>{r.label}</dt><dd>{r.value}</dd></div>{/each}</dl>
			</section>

		{/if}
		{#if mayHide}<HideSheet bind:open={hideOpen} kind={d.kind} tmdb={d.tmdb} name={d.name} genres={d.genres} hides={d.hides ?? []} {people} onchange={hidesChanged} />{/if}
		<Sheet bind:open={allCast} title={t('discover.titlePage.castAndCrew')} size="lg">
			<ul class="all-grid people">
				{#each d.cast as p, i (p.name + i)}
					<li><PersonCircle name={p.name} role={crewWord(p.role)} image={p.image} href={personHref(p.id)} /></li>
				{/each}
			</ul>
		</Sheet>

	</article>
{/if}
</PageLoader>
{/if}

{#if manage}
	{#if details?.movie}<CheckReleasesSheet bind:open={checkOpen} movie={details.movie} {folders} {rules} onpick={checkPicked} />{/if}
	<AddMovieDialog bind:this={addMovie} {folders} {rules} {gateDefault} loaded={choicesLoaded} failed={choicesFailed} onretry={loadAddChoices} onadded={(_m, t, choose) => void added(t, choose)} />
	<AddShowDialog bind:this={addShow} {folders} {rules} defaults={showDefaults} loaded={choicesLoaded} failed={choicesFailed} onretry={loadAddChoices} onadded={(_s, t, choose) => void added(t, choose)} />
{/if}
{#if mayAsk}
	<AskMovieDialog bind:this={askMovieDialog} onasked={(_m, r) => movieAsked(r)} onrefused={(_m, body) => { if (typeof body.server === 'string' && body.server) toasts.push(t('discover.titlePage.alreadyOnServer', { name: details?.name ?? kindWord, server: body.server }), 'info'); else if (typeof body.title_id === 'number') { toasts.push(t('discover.titlePage.alreadyInLibrary', { name: details?.name ?? kindWord }), 'info'); void goto(to(`/library/${body.title_id}`)); } }} />
	<AskShowDialog bind:this={askShow} onasked={showAsked} onrefused={(_s, body) => { if (typeof body.server === 'string' && body.server) toasts.push(t('discover.titlePage.alreadyOnServer', { name: details?.name ?? kindWord, server: body.server }), 'info'); else if (typeof body.title_id === 'number') { toasts.push(t('discover.titlePage.alreadyInLibrary', { name: details?.name ?? kindWord }), 'info'); void goto(to(`/library/${body.title_id}`)); } }} />
{/if}

<style>
	.all-grid { display: grid; grid-template-columns: repeat(auto-fill, minmax(132px, 1fr)); gap: 18px 14px; margin: 0; padding: 0; list-style: none; }
	.all-grid.people { grid-template-columns: repeat(auto-fill, minmax(104px, 1fr)); }
	.lead { max-width: 72ch; margin: 0; font: 400 16px/1.55 var(--font-ui); color: var(--text); }
	.d-left { display: flex; flex-direction: column; gap: 18px; min-width: 0; }
	.top-scores { display: contents; color: inherit; text-decoration: none; }
	#ratings { scroll-margin-top: 90px; }
	
	/* Every separator is one fixed 21px lead before its item, and the row is pulled 21px left and clipped there, so a line that wraps never starts with a lone dot. */
	.details-offline { max-width: 72ch; margin: 0 0 12px; font: 400 14px/1.45 var(--font-ui); color: var(--text-muted); }
	.details-offline strong { color: var(--text); font-weight: 600; }
	.calm-meta .sep { flex: none; width: 21px; text-align: center; color: var(--text-faint); }
	.calm-meta { margin: 0; margin-inline-start: -21px; clip-path: inset(-8px -8px -8px 21px); }
	.calm-meta > :first-child { margin-inline-start: 21px; }
	.calm-meta .it { display: inline-flex; align-items: center; white-space: nowrap; }
	.calm-meta :global(.mono li + li) { margin-left: 0; }
	.calm-meta :global(.mono li + li::before) { flex: none; width: 16px; margin: 0; text-align: center; }
	.calm-meta :global(.mono li:first-child::before) { content: '·'; flex: none; width: 21px; margin: 0; text-align: center; color: var(--text-faint); }
	.calm-meta :global(.mono li) { white-space: nowrap; }
	.calm-meta :global(.mono .n) { display: none; }
	.side-credits dt { color: var(--text-muted); font-weight: 500; }
	.side-credits a { color: inherit; }
	.side { display: grid; grid-template-columns: minmax(0, 1.6fr) minmax(0, 1fr); gap: 20px 48px; align-items: start; padding-bottom: 8px; }
	.side-credits { display: grid; gap: 10px; margin: 0; font: 500 14px/1.45 var(--font-ui); }
	.side-credits div { display: flex; flex-wrap: wrap; gap: 0 6px; }
	.side-credits dd { margin: 0; color: var(--text); }
	@media (max-width: 899px) { .side { grid-template-columns: minmax(0, 1fr); } }
	.calm-meta { display: flex; flex-wrap: wrap; align-items: center; gap: 6px 0; color: var(--text-muted); font: 500 15.5px/1.4 var(--font-ui); box-sizing: content-box; height: 1.4em; padding-top: .25em; margin-top: -.25em; overflow: hidden; } /* one line, with room for marks above the letters (Assamese) */
	.d-left .tagrow { margin-top: -6px; min-width: 0; }
	.atv { position: relative; margin-top: 32px; padding: 32px 0 40px; background: var(--atv-band); box-shadow: 0 0 0 100vmax var(--atv-band); clip-path: inset(0 -100vmax -100vmax -100vmax); --atv-band: color-mix(in srgb, var(--text) 7%, var(--bg)); --atv-card: rgb(255 255 255 / 10%); }
	:global([data-theme='light']) .atv { --atv-band: color-mix(in srgb, var(--text) 5%, var(--bg)); --atv-card: var(--bg); }
	.atv-scores :global(.list li) { padding: 0; border-top: 0; font-size: 15px; line-height: 20px; }
	.atv-scores :global(.list .n) { color: var(--text-muted); font: 400 15px/20px var(--font-ui); }
	.atv-scores :global(.list .v) { color: var(--text-muted); font: 400 15px/20px var(--font-ui); font-variant-numeric: tabular-nums; }
	.atv-h { margin: 0 0 13px; color: var(--text); font: 700 17px/21px var(--font-ui); }
	.atv-cards { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 20px; }
	.atv-card { min-width: 0; padding: 14px 16px 16px; border-radius: var(--r-card); background: var(--atv-card); }
	.atv-card h3 { margin: 0; padding-bottom: 8px; color: var(--text); font: 700 17px/21px var(--font-ui); }
	.atv-cap { margin: 0; padding-bottom: 5px; color: var(--text-muted); font: 400 11px/14px var(--font-ui); text-transform: uppercase; }
	.atv-text { margin: 0; color: var(--text-muted); font: 400 15px/20px var(--font-ui); }
	.atv-text.clamp { display: -webkit-box; -webkit-line-clamp: 4; line-clamp: 4; -webkit-box-orient: vertical; overflow: hidden; }
	.atv-rows { display: grid; gap: 2px; margin: 0; }
	.atv-rows div { display: flex; justify-content: space-between; gap: 12px; color: var(--text-muted); font: 400 15px/20px var(--font-ui); }
	.atv-rows dd { margin: 0; color: var(--text-muted); font-variant-numeric: tabular-nums; }
	.atv-grid { display: grid; grid-template-columns: repeat(3, minmax(0, 1fr)); gap: 20px; margin: 0; }
	.atv-grid dt { color: var(--text); font: 400 12px/16px var(--font-ui); }
	.atv-grid dd { margin: 0; color: var(--text-muted); font: 400 12px/16px var(--font-ui); overflow-wrap: anywhere; }
	.atv-h3 { margin: 22px 0 13px; color: var(--text); font: 700 17px/21px var(--font-ui); }
	/* Links out sit under the facts line as small chips; the whole chip is the link, 44px tall on touch phones. */
	.d-left .out-links { margin-top: -8px; }
	.tagchips.out-links li { padding: 0; min-height: 28px; color: var(--text-muted); font-size: 12px; }
	.out-links a { display: inline-flex; align-items: center; min-height: inherit; padding: 0 12px; color: inherit; text-decoration: none; }
	.tagchips.out-links li:hover { color: var(--text); border-color: var(--text-faint); }
	@media (max-width: 767px) and (pointer: coarse) { .tagchips.out-links li { min-height: 44px; } }
	@media (max-width: 899px) { .atv-cards { grid-template-columns: minmax(0, 1fr); } .atv-grid { grid-template-columns: repeat(2, minmax(0, 1fr)); gap: 14px 16px; } }
	.fb { display: inline-flex; align-items: center; gap: 4px; height: 22px; padding: 0 7px; border-radius: calc(5px * var(--radius-scale, 1)); border: 1.5px solid currentColor; font: 700 11.5px/1 var(--font-ui); letter-spacing: .03em; white-space: nowrap; }
	.tagchips { display: flex; flex-wrap: wrap; gap: 6px; margin: 0; padding: 0; list-style: none; }
	.tagchips li { display: inline-flex; align-items: center; min-height: 30px; padding: 0 12px; border: 1px solid var(--line); border-radius: var(--r-pill); color: var(--text); font: 500 13px/1 var(--font-ui); }
</style>
