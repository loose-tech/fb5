import { writable, type Writable } from 'svelte/store';

export interface QueryStore<T> extends Writable<T> {
	value(): T;
}

function parse<T>(raw: string | null, fallback: T): T {
	if (raw === null) return fallback;
	if (typeof fallback === 'number') {
		const n = Number(raw);
		return (Number.isNaN(n) ? fallback : n) as T;
	}
	if (typeof fallback === 'boolean') {
		if (raw === 'true') return true as T;
		if (raw === 'false') return false as T;
		return fallback;
	}
	return raw as T;
}

export function query<T = string | undefined>(
	name: string,
	defaultValue?: T
): QueryStore<T> {
	const initial =
		typeof window !== 'undefined'
			? parse(new URLSearchParams(window.location.search).get(name), defaultValue as T)
			: (defaultValue as T);

	let current = initial;
	const store = writable<T>(initial);

	if (typeof window !== 'undefined') {
		store.subscribe((v) => {
			current = v;
			const url = new URL(window.location.href);
			const empty =
				v === '' ||
				v === null ||
				v === undefined ||
				v === defaultValue;

			if (empty) {
				url.searchParams.delete(name);
			} else {
				url.searchParams.set(name, String(v));
			}

			history.replaceState(history.state, '', url);
		});
	} else {
		store.subscribe((v) => {
			current = v;
		});
	}

	return {
		...store,
		value: () => current
	};
}

export function queries<Pairs extends ReadonlyArray<readonly [string, unknown?]>>(
	...nameDefaults: Pairs
): Array<QueryStore<Pairs[number] extends readonly [string, infer V] ? V : string | undefined>> {
	return nameDefaults.map(([name, def]) => query(name, def)) as any;
}
