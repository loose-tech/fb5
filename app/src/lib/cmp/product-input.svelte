<script lang="ts">
	import Button from '#lib/cmp/button.svelte';
	import Input from '#cmp/input.svelte';
	import Upload from '#lib/cmp/upload.svelte';
	import { cardUrl, isImage, type Metadata } from '#lib/upload.ts';
	import type { Product } from '#lib/products.ts';

	let {
		item = $bindable(),
		edit = false,
		media = [],
		busy = false,
		err = '',
		onSave,
		onCancel,
		onUploaded
	}: {
		item: Product | Product[];
		edit?: boolean;
		media?: Metadata[];
		busy?: boolean;
		err?: string;
		onSave: (rows: Product[]) => void | Promise<void>;
		onCancel: () => void;
		onUploaded?: (id: string, rows: Metadata[]) => void | Promise<void>;
	} = $props();

	let tag = $state('');
	let pr = $state(false);

	const rows = $derived(Array.isArray(item) ? item : [item]);
	const one = $derived(Array.isArray(item) ? null : item);

	function addTag(row: Product) {
		const v = tag.trim();
		if (!v || row.variants.includes(v)) return;
		row.variants = [...row.variants, v];
		tag = '';
	}

	function dropTag(row: Product, v: string) {
		row.variants = row.variants.filter((x) => x !== v);
	}

	function dropPhoto(row: Product, src: string) {
		if (src.startsWith('blob:')) URL.revokeObjectURL(src);
		row.photos = (row.photos ?? []).filter((x) => x !== src);
	}

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		await onSave(rows);
	}
</script>

<form
	onsubmit={submit}
	class="flex flex-col gap-4 rounded-xl border border-zinc-800 bg-zinc-900 p-5"
>
	{#if err}<p class="text-xs text-rose-300">{err}</p>{/if}

	{#each rows as row, i (row.id || i)}
		<div class="grid gap-3 sm:grid-cols-2">
			<Input id="sku-{row.id || i}" bind:value={row.sku} placeholder="SKU" />
			<Input id="name-{row.id || i}" bind:value={row.name} placeholder="Name" />
			<Input id="desc-{row.id || i}" bind:value={row.description} placeholder="Description" />
			<Input id="price-{row.id || i}" bind:value={row.price} placeholder="Price" />
			<Input
				id="comm-{row.id || i}"
				bind:value={row.commission}
				type="number"
				placeholder="Commission"
			/>
		</div>

		{#if edit || row.id}
			<div class="flex flex-col gap-3 border-t border-zinc-800 pt-3">
				<div class="flex gap-2">
					<Input
						id="variant"
						bind:value={tag}
						placeholder="Variant"
						onkeydown={(e: KeyboardEvent) => e.key === 'Enter' && (e.preventDefault(), addTag(row))}
					/>
					<Button type="button" onclick={() => addTag(row)}>Add</Button>
				</div>

				{#if row.variants.length}
					<div class="flex flex-wrap gap-2">
						{#each row.variants as v (v)}
							<span class="rounded bg-zinc-800 px-2 py-1 text-xs">
								{v}
								<button type="button" onclick={() => dropTag(row, v)}>×</button>
							</span>
						{/each}
					</div>
				{/if}

				{#if row.id}
					<Upload
						filter={{ public: true, protected: false, of: row.id }}
						admin={edit}
						onUploaded={(up) => onUploaded?.(row.id, up)}
					/>
				{/if}

				{#if (row.photos?.length ?? 0) > 0}
					<div class="flex flex-wrap gap-2">
						{#each row.photos ?? [] as src (src)}
							<div class="relative">
								{#if isImage(src) || src.includes('/view?') || src.startsWith('blob:')}
									<img {src} alt={row.name} class="h-16 w-16 rounded object-cover" />
								{:else}
									<div
										class="flex h-16 w-16 items-center justify-center rounded bg-zinc-800 text-xs"
									>
										file
									</div>
								{/if}
								<button
									type="button"
									class="absolute top-0 right-0 bg-black/70 px-1 text-xs"
									onclick={() => dropPhoto(row, src)}
								>
									×
								</button>
							</div>
						{/each}
					</div>
				{/if}
			</div>
		{/if}
	{/each}

	{#if one && media.length}
		<p class="text-[11px] text-zinc-400">Synced media: {media.map(cardUrl).length}</p>
	{/if}

	<div class="flex justify-end gap-2">
		<Button type="button" onclick={onCancel} disabled={busy}>Cancel</Button>
		<Button type="submit" disabled={busy}>{busy ? 'Saving' : edit ? 'Save' : 'Create'}</Button>
	</div>
</form>
