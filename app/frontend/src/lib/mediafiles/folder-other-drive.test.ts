import { describe, expect, it } from 'vitest';
import { render } from 'svelte/server';
import type { LibraryFolder } from '#lib/core/types.ts';
import FolderOtherDrive from './FolderOtherDrive.svelte';

const folder = { id: 7, path: '/movies' } as LibraryFolder;
const body = (canEdit: boolean) => render(FolderOtherDrive, { props: { folder, canEdit, onsaved: () => {} } }).body;

describe('Not the usual drive', () => {
	it('says what to do and offers Use this drive', () => {
		expect(body(true)).toContain('data-testid="other-drive-7"');
		expect(body(true)).toContain('does not look like the drive used before');
		expect(body(true)).toMatch(/<button.*Use this drive.*<\/button>/);
	});
	it('has no button for a person who cannot change settings', () => {
		expect(body(false)).toContain('does not look like the drive used before');
		expect(body(false)).not.toContain('<button');
	});
});
