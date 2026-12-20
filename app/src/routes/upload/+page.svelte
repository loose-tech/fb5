<script lang="ts">
	import { onMount } from 'svelte';

	const sUrl = import.meta.env.VITE_API_URL;
	const OWNER_KEY = 'fb5:owner_uuid';
	const SEEN_KEY = 'fb5:seen_cards';

	type TabMode = 'all' | 'public' | 'protected' | 'useronly' | 'seen';

	type Metadata = {
		id: string;
		ext: string;
		originalName: string;
		index: number;
		group: string;
		crt: string;
		blob: string;
		protected: boolean;
		user?: string;
		owner: string;
		url?: string;
	};

	type QueueItem = {
		id: string;
		file: File;
		preview: string;
		protected: boolean;
		status: 'queued' | 'uploading' | 'done' | 'error';
		attempt: number;
		error?: string;
	};

	type SeenCard = {
		id: string;
		name: string;
		ext: string;
		protected: boolean;
		owner: string;
		url: string;
		seenAt: string;
	};

	const imgExts = new Set(['.png', '.jpg', '.jpeg', '.webp']);

	function getOrCreateOwner(): string {
		if (typeof localStorage === 'undefined') return crypto.randomUUID();
		const saved = localStorage.getItem(OWNER_KEY);
		if (saved) return saved;
		const fresh = crypto.randomUUID();
		localStorage.setItem(OWNER_KEY, fresh);
		return fresh;
	}

	function readSeen(): Record<string, SeenCard> {
		if (typeof localStorage === 'undefined') return {};
		try {
			return JSON.parse(localStorage.getItem(SEEN_KEY) || '{}') as Record<string, SeenCard>;
		} catch {
			return {};
		}
	}

	let owner = $state(getOrCreateOwner());
	let items = $state<Metadata[]>([]);
	let seen = $state<Record<string, SeenCard>>(readSeen());
	let queue = $state<QueueItem[]>([]);
	let tab = $state<TabMode>('all');
	let defaultProtected = $state(false);
	let uploading = $state(false);
	let dragging = $state(false);
	let error = $state('');

	function viewHref(id: string) {
		return `${sUrl}/view?id=${encodeURIComponent(id)}`;
	}

	function persistSeen(next: Record<string, SeenCard>) {
		seen = next;
		try {
			localStorage.setItem(SEEN_KEY, JSON.stringify(next));
		} catch {
			// Ignore storage quota errors
		}
	}

	function markSeen(card: Omit<SeenCard, 'seenAt'>) {
		if (!imgExts.has((card.ext || '').toLowerCase())) return;
		persistSeen({
			...seen,
			[card.id]: { ...card, seenAt: new Date().toISOString() }
		});
	}

	function rotateOwner() {
		owner = crypto.randomUUID();
		localStorage.setItem(OWNER_KEY, owner);
		void loadList();
	}

	function enqueue(files: FileList | null) {
		if (!files) return;
		const added: QueueItem[] = [];
		for (const file of files) {
			added.push({
				id: crypto.randomUUID(),
				file,
				preview: URL.createObjectURL(file),
				protected: defaultProtected,
				status: 'queued',
				attempt: 0
			});
		}
		queue = [...queue, ...added];
	}

	function patchQueue(id: string, patch: Partial<QueueItem>) {
		queue = queue.map((q) => (q.id === id ? { ...q, ...patch } : q));
	}

	function removeQueue(id: string) {
		const row = queue.find((q) => q.id === id);
		if (row) URL.revokeObjectURL(row.preview);
		queue = queue.filter((q) => q.id !== id);
	}

	async function loadList() {
		error = '';
		if (tab === 'seen') return;

		const params = new URLSearchParams({ of: owner, limit: '100' });
		if (tab === 'all') params.set('pp', '1');
		if (tab === 'public') params.set('p', '1');
		if (tab === 'protected') params.set('pr', '1');
		if (tab === 'useronly') {
			params.set('pp', '1');
			params.set('mine', '1');
		}

		const res = await fetch(`${sUrl}/list?${params.toString()}`, {
			credentials: 'include'
		});
		if (!res.ok) {
			const body = await res.json().catch(() => null);
			error = body?.error ?? `list failed (${res.status})`;
			items = [];
			return;
		}
		const body = (await res.json()) as { items?: Metadata[] };
		items = body.items ?? [];
	}

	async function uploadWithRetry(item: QueueItem, maxAttempts = 3): Promise<Metadata[]> {
		let lastErr: unknown;
		for (let attempt = 1; attempt <= maxAttempts; attempt++) {
			patchQueue(item.id, { status: 'uploading', attempt, error: undefined });
			const form = new FormData();
			form.append('files', item.file, item.file.name);

			const query = new URLSearchParams({
				owner,
				protected: String(item.protected)
			});

			try {
				const res = await fetch(`${sUrl}/upload?${query.toString()}`, {
					method: 'POST',
					credentials: 'include',
					body: form
				});
				const body = await res.json().catch(() => null);
				if (res.ok) {
					return (body?.items ?? []) as Metadata[];
				}
				lastErr = new Error(body?.error ?? `upload failed (${res.status})`);
				if (res.status < 500) break;
			} catch (err) {
				lastErr = err;
			}
			if (attempt < maxAttempts) {
				await new Promise((r) => setTimeout(r, 250 * 2 ** (attempt - 1)));
			}
		}
		throw lastErr instanceof Error ? lastErr : new Error('upload failed');
	}

	async function sendAll() {
		if (!queue.length) return;
		error = '';
		uploading = true;
		try {
			const snapshot = [...queue];
			await Promise.all(
				snapshot.map(async (item) => {
					try {
						const created = await uploadWithRetry(item);
						for (const m of created) {
							markSeen({
								id: m.id,
								name: m.originalName || item.file.name,
								ext: m.ext || '',
								protected: m.protected,
								owner: m.owner || owner,
								url: m.url || viewHref(m.id)
							});
						}
						patchQueue(item.id, { status: 'done' });
						URL.revokeObjectURL(item.preview);
					} catch (err) {
						const msg = err instanceof Error ? err.message : 'upload failed';
						patchQueue(item.id, { status: 'error', error: msg });
						error = msg;
					}
				})
			);
			queue = queue.filter((q) => q.status === 'error');
			await loadList();
		} finally {
			uploading = false;
		}
	}

	const cards = $derived.by(() => {
		if (tab === 'seen') {
			return Object.values(seen).sort((a, b) => b.seenAt.localeCompare(a.seenAt));
		}
		return items.map((m) => ({
			id: m.id,
			name: m.originalName || m.blob,
			ext: m.ext || '',
			protected: m.protected,
			owner: m.owner || owner,
			url: m.url || viewHref(m.id),
			seenAt: m.crt || ''
		}));
	});

	onMount(loadList);
</script>

<div class="mx-auto flex max-w-5xl flex-col gap-4 bg-zinc-950 p-4 text-zinc-100">
	<div
		role="region"
		aria-label="Upload dropzone"
		class="rounded-xl border border-dashed p-5 text-center transition {dragging
			? 'border-sky-400 bg-sky-500/10'
			: 'border-zinc-700 bg-zinc-900/80'}"
		ondragover={(e) => {
			e.preventDefault();
			dragging = true;
		}}
		ondragleave={() => (dragging = false)}
		ondrop={(e) => {
			e.preventDefault();
			dragging = false;
			enqueue(e.dataTransfer?.files ?? null);
		}}
	>
		<p class="text-sm font-medium text-zinc-100">Drop files or choose (PNG, JPG, WEBP, PDF)</p>
		<input
			type="file"
			multiple
			class="mx-auto mt-2.5 block text-xs text-zinc-300 file:mr-3 file:rounded-md file:border-0 file:bg-zinc-800 file:px-3 file:py-1.5 file:text-zinc-100 hover:file:bg-zinc-700"
			onchange={(e) => {
				const input = e.currentTarget as HTMLInputElement;
				enqueue(input.files);
				input.value = '';
			}}
		/>
		<div class="mt-3 flex flex-wrap items-center justify-center gap-2 text-xs text-zinc-300">
			<label class="inline-flex items-center gap-1.5">
				<input type="checkbox" bind:checked={defaultProtected} class="accent-sky-500" />
				<span>protected</span>
			</label>
			<span
				class="rounded bg-zinc-800 px-2 py-0.5 font-mono text-[11px] text-zinc-200"
				title={owner}
			>
				{owner.slice(0, 8)}
			</span>
			<button
				type="button"
				onclick={rotateOwner}
				class="rounded border border-zinc-700 bg-zinc-800 px-2 py-0.5 text-zinc-100 hover:bg-zinc-700"
			>
				new owner
			</button>
		</div>
	</div>

	{#if queue.length > 0}
		<div class="divide-y divide-zinc-800 rounded-xl border border-zinc-800 bg-zinc-900">
			<div class="flex items-center justify-between px-3 py-2 text-xs">
				<span class="font-medium text-zinc-200">Queue ({queue.length})</span>
				<button
					type="button"
					disabled={uploading}
					onclick={sendAll}
					class="rounded bg-sky-500 px-3 py-1 font-medium text-zinc-950 hover:bg-sky-400 disabled:opacity-50"
				>
					{uploading ? 'Uploading...' : 'Upload'}
				</button>
			</div>
			{#each queue as q (q.id)}
				<div class="flex items-center justify-between gap-2 px-3 py-2 text-xs">
					<span class="truncate text-zinc-200">{q.file.name}</span>
					<div class="flex shrink-0 items-center gap-2">
						<span class="text-zinc-400">
							{q.status}{q.attempt > 0 ? ` #${q.attempt}` : ''}
						</span>
						<button
							type="button"
							onclick={() => removeQueue(q.id)}
							class="text-zinc-500 hover:text-zinc-200"
							aria-label="Remove file"
						>
							✕
						</button>
					</div>
				</div>
			{/each}
		</div>
	{/if}

	{#if error}
		<p class="rounded-lg border border-rose-500/40 bg-rose-950/60 px-3 py-2 text-xs text-rose-200">
			{error}
		</p>
	{/if}

	<div class="flex items-center justify-between gap-2 text-xs">
		<div class="flex flex-wrap gap-1">
			{#each ['all', 'public', 'protected', 'useronly', 'seen'] as const as mode}
				<button
					type="button"
					onclick={() => {
						tab = mode;
						void loadList();
					}}
					class="rounded-md px-2.5 py-1 font-medium transition {tab === mode
						? 'bg-zinc-100 text-zinc-950'
						: 'bg-zinc-900 text-zinc-300 ring-1 ring-zinc-800 hover:bg-zinc-800'}"
				>
					{mode === 'seen' ? `seen (${Object.keys(seen).length})` : mode}
				</button>
			{/each}
		</div>
		<button
			type="button"
			onclick={loadList}
			class="rounded-md border border-zinc-800 bg-zinc-900 px-2.5 py-1 text-zinc-200 hover:bg-zinc-800"
		>
			refresh
		</button>
	</div>

	<div class="grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4">
		{#each cards as card (card.id)}
			<a
				href={card.url}
				target="_blank"
				rel="noreferrer"
				onclick={() => markSeen(card)}
				class="group flex flex-col gap-1.5 rounded-xl border border-zinc-800 bg-zinc-900 p-2 transition hover:border-sky-400"
			>
				{#if imgExts.has((card.ext || '').toLowerCase())}
					<img
						src={card.url}
						alt={card.name}
						class="h-32 w-full rounded-lg bg-zinc-800 object-cover"
					/>
				{:else}
					<div
						class="flex h-32 w-full items-center justify-center rounded-lg bg-zinc-800 text-xs font-semibold text-zinc-300"
					>
						{(card.ext || 'file').replace(/^\./, '').toUpperCase()}
					</div>
				{/if}
				<div class="flex items-center justify-between gap-1 text-xs">
					<span class="truncate font-medium text-zinc-100">{card.name}</span>
					<span class="shrink-0 rounded bg-zinc-800 px-1.5 py-0.5 text-[10px] text-zinc-300">
						{card.protected ? 'priv' : 'pub'}
					</span>
				</div>
			</a>
		{:else}
			<p
				class="col-span-full rounded-xl border border-dashed border-zinc-800 bg-zinc-900/50 p-8 text-center text-xs text-zinc-400"
			>
				Nothing here yet.
			</p>
		{/each}
	</div>
</div>
