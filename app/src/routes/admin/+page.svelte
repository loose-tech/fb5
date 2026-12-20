<script lang="ts">
	import { onMount } from 'svelte';
	import Button from '#lib/cmp/button.svelte';
	import DevProtected from '#lib/cmp/dev-protected.svelte';
	import {
		INIT,
		blank,
		clone,
		createRow,
		loadAll,
		loadMedia,
		norm,
		saveRow,
		type Product
	} from '#lib/products.ts';
	import { cardUrl, isImage, type Metadata } from '#lib/upload.ts';
	import ProductInput from '#lib/cmp/product-input.svelte';

	let list = $state<Product[]>(INIT.map(clone));
	let active = $state<Product | Product[] | null>(null);
	let edit = $state(false);
	let media = $state<Record<string, Metadata[]>>({});
	let busy = $state(false);
	let err = $state('');

	const pics = (p: Product) => {
		const urls = media[p.id]?.map(cardUrl) ?? [];
		return urls.length ? urls : (p.photos ?? []);
	};

	function openNew() {
		err = '';
		edit = false;
		active = blank();
	}

	function openEdit(row: Product) {
		err = '';
		edit = true;
		active = clone(row);
	}

	function openBulk() {
		err = '';
		edit = true;
		active = list.map(clone);
	}

	async function sync(id: string) {
		if (!id) return;
		const rows = await loadMedia(id, false).catch(() => []);
		media[id] = rows;
		const urls = rows.map(cardUrl);
		const row = list.find((x) => x.id === id);
		if (row && urls.length) row.photos = [...new Set([...(row.photos ?? []), ...urls])];
	}

	async function refresh() {
		busy = true;
		err = '';
		try {
			const rows = await loadAll(true);
			if (rows.length) list = rows;
			await Promise.all(list.map((x) => sync(x.id)));
		} catch (e) {
			err = e instanceof Error ? e.message : 'Load failed';
		} finally {
			busy = false;
		}
	}

	async function onSave(rows: Product[]) {
		busy = true;
		err = '';
		try {
			for (const row of rows) {
				if (!row.name.trim() || !row.price.trim()) throw new Error('Name and price required');

				if (!row.id) {
					const { res, body } = await createRow(row);
					if (!res.success) throw new Error(res.error ?? 'Create failed');
					const created = norm(res.data ?? { ...row, ...body, id: crypto.randomUUID() });
					list = [created, ...list];
					if (!Array.isArray(active)) {
						edit = true;
						active = clone(created);
					}
					continue;
				}

				const res = await saveRow(row);
				if (!res.success) throw new Error(res.error ?? 'Save failed');
				const saved = norm(res.data ?? row);
				list = list.map((x) => (x.id === saved.id ? saved : x));
			}
			if (Array.isArray(active) || edit) active = null;
		} catch (e) {
			err = e instanceof Error ? e.message : 'Save failed';
		} finally {
			busy = false;
		}
	}

	async function onUploaded(id: string, rows: Metadata[]) {
		const urls = rows.map(cardUrl);
		if (active && !Array.isArray(active) && active.id === id) {
			active.photos = [...new Set([...(active.photos ?? []), ...urls])];
		}
		await sync(id);
	}

	onMount(refresh);
</script>

<DevProtected>
	<main class="mx-auto flex max-w-5xl flex-col gap-5 p-6 text-zinc-100">
		<header class="flex items-center justify-between border-b border-zinc-800 pb-4">
			<h1 class="text-xl font-semibold">Products</h1>
			<div class="flex gap-2">
				<Button type="button" onclick={refresh} disabled={busy}>
					{busy ? 'Syncing' : 'Refresh'}
				</Button>
				<Button type="button" onclick={openBulk} disabled={!list.length}>Bulk</Button>
				<Button type="button" onclick={openNew}>New</Button>
			</div>
		</header>

		{#if active}
			<ProductInput
				bind:item={active}
				{edit}
				media={active && !Array.isArray(active) ? (media[active.id] ?? []) : []}
				{busy}
				{err}
				{onSave}
				onCancel={() => (active = null)}
				{onUploaded}
			/>
		{/if}

		<section class="grid gap-3">
			{#each list as row (row.id)}
				{@const srcs = pics(row)}
				<article class="flex flex-col gap-3 rounded-xl border border-zinc-800 bg-zinc-900/70 p-4">
					<div class="flex items-start justify-between gap-4">
						<div>
							<h2 class="font-medium">
								{row.name}
								<span class="font-mono text-xs text-zinc-400">{row.sku}</span>
							</h2>
							{#if row.description}<p class="text-xs text-zinc-400">{row.description}</p>{/if}
							<p class="mt-1 text-xs text-emerald-300">{row.price} · {row.commission}%</p>
						</div>
						<div class="flex gap-2">
							<Button type="button" onclick={() => sync(row.id)}>
								Media ({media[row.id]?.length ?? 0})
							</Button>
							<Button type="button" onclick={() => openEdit(row)}>Edit</Button>
						</div>
					</div>
					{#if srcs.length}
						<div class="flex flex-wrap gap-2">
							{#each srcs as src (src)}
								{#if isImage(src) || src.includes('/view?') || src.startsWith('blob:')}
									<img {src} alt={row.name} class="h-14 w-14 rounded object-cover" />
								{/if}
							{/each}
						</div>
					{/if}
				</article>
			{/each}
		</section>
	</main>
</DevProtected>
