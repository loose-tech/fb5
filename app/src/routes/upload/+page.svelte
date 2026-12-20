<script lang="ts">
	import { onMount } from 'svelte';
	import { cardUrl, isImage, list, type Metadata } from '#lib/upload.ts';
	import Upload from '#cmp/upload.svelte';

	type Tab = 'all' | 'public' | 'protected' | 'mine';

	let items = $state<Metadata[]>([]);
	let tab = $state<Tab>('all');
	let ofFilter = $state('');
	let prUpload = $state(false);
	let adminMode = $state(false);
	let limit = $state(12);
	let offset = $state(0);
	let loading = $state(false);
	let error = $state('');

	async function load(nextOffset = offset) {
		loading = true;
		error = '';
		offset = Math.max(0, nextOffset);
		try {
			items = await list(
				{
					of: ofFilter.trim() || undefined,
					pp: tab === 'all',
					p: tab === 'public',
					pr: tab === 'protected',
					mine: tab === 'mine',
					limit,
					offset
				},
				adminMode
			);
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
	<Upload bind:of={ofFilter} bind:pr={prUpload} admin={adminMode} onUploaded={() => load(0)} />

	<div
		class="flex flex-wrap items-center justify-between gap-2 rounded-xl border border-zinc-800 bg-zinc-900 p-3 text-xs"
	>
		<div class="flex flex-wrap gap-1">
			{#each ['all', 'public', 'protected', 'mine'] as const as mode}
				<button
					type="button"
					onclick={() => {
						tab = mode;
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
				<input type="checkbox" bind:checked={adminMode} onchange={() => load(0)} />
				<span>admin</span>
			</label>
			<label class="inline-flex items-center gap-1 text-zinc-300">
				<span>size</span>
				<input
					type="number"
					min="1"
					max="100"
					bind:value={limit}
					onchange={() => load(0)}
					class="w-16 rounded border border-zinc-700 bg-zinc-950 px-2 py-1"
				/>
			</label>
			<button
				type="button"
				onclick={() => load(offset)}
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
		<span>offset: {offset} · size: {limit}</span>
		<div class="flex gap-2">
			<button
				type="button"
				disabled={loading || offset === 0}
				onclick={() => load(offset - limit)}
				class="rounded border border-zinc-700 bg-zinc-900 px-3 py-1 disabled:opacity-40"
			>
				Prev
			</button>
			<button
				type="button"
				disabled={loading || items.length < limit}
				onclick={() => load(offset + limit)}
				class="rounded border border-zinc-700 bg-zinc-900 px-3 py-1 disabled:opacity-40"
			>
				Next
			</button>
		</div>
	</div>
</div>
