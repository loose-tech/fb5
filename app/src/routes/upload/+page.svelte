<script lang="ts">
	import { onMount } from 'svelte';
	import { cardUrl, isImage, list, type Filter, type Metadata } from '#lib/upload.ts';
	import Upload from '#cmp/upload.svelte';

	type Tab = 'all' | 'public' | 'protected' | 'mine';

	let items = $state<Metadata[]>([]);
	let tab = $state<Tab>('all');
	let admin = $state(false);
	let attempts = $state(1);
	let loading = $state(false);
	let error = $state('');

	let filter = $state<Filter>({
		all: true,
		public: true,
		protected: false,
		mine: false,
		of: '',
		limit: 12,
		offset: 0
	});

	function syncTabToFilter(mode: Tab) {
		tab = mode;
		filter.all = mode === 'all';
		filter.public = mode === 'public' || mode === 'all';
		filter.protected = mode === 'protected';
		filter.mine = mode === 'mine';
	}

	async function load(nextOffset = filter.offset ?? 0) {
		loading = true;
		error = '';
		filter.offset = Math.max(0, nextOffset);

		try {
			items = await list(filter, admin);
		} catch (err) {
			error = err instanceof Error ? err.message : 'failed to load list';
			items = [];
		} finally {
			loading = false;
		}
	}

	onMount(() => {
		void load(0);
	});
</script>

<div class="mx-auto flex max-w-5xl flex-col gap-4 p-4 text-zinc-100">
	<Upload bind:filter {admin} {attempts} onUploaded={() => load(0)} />

	<div
		class="flex flex-wrap items-end gap-4 rounded-xl border border-zinc-800 bg-black p-3 text-xs"
	>
		<label class="inline-flex items-center gap-2 text-zinc-200">
			<input
				type="checkbox"
				id="protected"
				bind:checked={filter.protected}
				onchange={() => {
					filter.public = !filter.protected;
					if (tab !== 'all' && tab !== 'mine') {
						syncTabToFilter(filter.protected ? 'protected' : 'public');
					}
				}}
			/>
			<span>protected</span>
		</label>

		<label class="flex flex-col gap-1 text-zinc-300">
			<span>owner (`of`)</span>
			<input
				type="text"
				bind:value={filter.of}
				onkeydown={(e) => {
					if (e.key === 'Enter') void load(0);
				}}
				placeholder="optional owner"
				class="w-64 rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1 text-zinc-100"
			/>
		</label>

		<label class="flex flex-col gap-1 text-zinc-300">
			<span>attempts</span>
			<input
				type="number"
				min="1"
				max="5"
				bind:value={attempts}
				class="w-20 rounded border border-zinc-700 bg-zinc-950 px-2.5 py-1 text-zinc-100"
			/>
		</label>

		<button
			type="button"
			onclick={() => void load(0)}
			class="rounded border border-zinc-700 bg-zinc-800 px-3 py-1.5 hover:bg-zinc-700"
		>
			Apply
		</button>
	</div>

	<div
		class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-zinc-800 bg-zinc-900 p-3 text-xs"
	>
		<div class="flex flex-wrap gap-1">
			{#each ['all', 'public', 'protected', 'mine'] as const as mode}
				<button
					type="button"
					onclick={() => {
						syncTabToFilter(mode);
						void load(0);
					}}
					class="rounded-md px-2.5 py-1 font-medium {tab === mode
						? 'bg-zinc-100 text-zinc-950'
						: 'bg-zinc-800 text-zinc-300 hover:bg-zinc-700'}"
				>
					{mode}
				</button>
			{/each}
		</div>

		<div class="flex flex-wrap items-center gap-2">
			<label class="inline-flex items-center gap-1.5 text-zinc-300">
				<input type="checkbox" bind:checked={admin} onchange={() => void load(0)} />
				<span>admin</span>
			</label>
			<label class="inline-flex items-center gap-1 text-zinc-300">
				<span>size</span>
				<input
					type="number"
					min="1"
					max="100"
					bind:value={filter.limit}
					onchange={() => void load(0)}
					class="w-16 rounded border border-zinc-700 bg-zinc-950 px-2 py-1"
				/>
			</label>
			<button
				type="button"
				onclick={() => void load(filter.offset ?? 0)}
				class="rounded border border-zinc-700 bg-zinc-800 px-2.5 py-1 hover:bg-zinc-700"
			>
				Refresh
			</button>
		</div>
	</div>

	{#if error}
		<p class="rounded-lg border border-rose-500/40 bg-rose-950/60 px-3 py-2 text-xs text-rose-200">
			{error}
		</p>
	{/if}

	<div class="grid grid-cols-2 gap-3 sm:grid-cols-3 md:grid-cols-4">
		{#each items as item (item.id)}
			<a
				href={cardUrl(item)}
				target="_blank"
				rel="noreferrer"
				class="flex flex-col gap-1.5 rounded-xl border border-zinc-800 bg-zinc-900 p-2 hover:border-sky-400"
			>
				{#if isImage(item.ext)}
					<img
						src={cardUrl(item)}
						alt={item.originalName || item.blob}
						class="h-32 w-full rounded-lg bg-zinc-800 object-cover"
					/>
				{:else}
					<div
						class="flex h-32 w-full items-center justify-center rounded-lg bg-zinc-800 text-xs text-zinc-300"
					>
						{(item.ext || 'file').replace(/^\./, '').toUpperCase()}
					</div>
				{/if}
				<div class="flex items-center justify-between gap-1 text-xs">
					<span class="truncate">{item.originalName || item.blob}</span>
					<span class="rounded bg-zinc-800 px-1.5 py-0.5 text-[10px]">
						{item.protected ? 'priv' : 'pub'}
					</span>
				</div>
			</a>
		{:else}
			<p
				class="col-span-full rounded-xl border border-dashed border-zinc-800 p-8 text-center text-xs text-zinc-400"
			>
				{loading ? 'Loading...' : 'No items.'}
			</p>
		{/each}
	</div>

	<div class="flex items-center justify-between text-xs text-zinc-300">
		<span>offset: {filter.offset ?? 0} · size: {filter.limit ?? 12}</span>
		<div class="flex gap-2">
			<button
				type="button"
				disabled={loading || (filter.offset ?? 0) === 0}
				onclick={() => void load((filter.offset ?? 0) - (filter.limit ?? 12))}
				class="rounded border border-zinc-700 bg-zinc-900 px-3 py-1 disabled:opacity-40"
			>
				Prev
			</button>
			<button
				type="button"
				disabled={loading || items.length < (filter.limit ?? 12)}
				onclick={() => void load((filter.offset ?? 0) + (filter.limit ?? 12))}
				class="rounded border border-zinc-700 bg-zinc-900 px-3 py-1 disabled:opacity-40"
			>
				Next
			</button>
		</div>
	</div>
</div>
