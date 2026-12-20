<script lang="ts">
	import { onDestroy } from 'svelte';
	import Button from '#lib/cmp/button.svelte';
	import Input from '#cmp/input.svelte';
	import { cardUrl, isImage, upload, type Metadata } from '#lib/upload.ts';
	import type { ProductUpdateBody } from '#lib/products.ts';

	type DraftPhoto = {
		id: string;
		file: File;
		preview: string;
	};

	let {
		form = $bindable(),
		prefix,
		productId,
		showMedia = true,
		protectedUpload = $bindable(false),
		adminUpload = false,
		onMediaUploaded
	}: {
		form: Pick<ProductUpdateBody, 'sku' | 'name' | 'description' | 'price' | 'commission'> &
			Partial<Pick<ProductUpdateBody, 'variants' | 'photos'>>;
		prefix: string;
		productId?: string;
		showMedia?: boolean;
		protectedUpload?: boolean;
		adminUpload?: boolean;
		onMediaUploaded?: (items: Metadata[]) => void | Promise<void>;
	} = $props();

	let fileInput = $state<HTMLInputElement | null>(null);
	let drafts = $state<DraftPhoto[]>([]);
	let media = $state({
		variantInput: '',
		dragging: false,
		uploading: false,
		error: ''
	});

	function addVariant() {
		const v = media.variantInput.trim();
		if (!v) return;
		form.variants = form.variants ?? [];
		if (!form.variants.includes(v)) {
			form.variants = [...form.variants, v];
		}
		media.variantInput = '';
	}

	function removeVariant(variant: string) {
		form.variants = (form.variants ?? []).filter((item) => item !== variant);
	}

	function removePhoto(photo: string) {
		if (photo.startsWith('blob:')) URL.revokeObjectURL(photo);
		form.photos = (form.photos ?? []).filter((item) => item !== photo);
	}

	function queueFiles(fileList: FileList | File[] | null) {
		if (!fileList) return;
		const incoming = Array.from(fileList).filter((f) => f.type.startsWith('image/'));
		if (!incoming.length) return;

		const next: DraftPhoto[] = incoming.map((file) => ({
			id: crypto.randomUUID(),
			file,
			preview: URL.createObjectURL(file)
		}));
		drafts = [...drafts, ...next];
	}

	function removeDraft(id: string) {
		const found = drafts.find((d) => d.id === id);
		if (found) URL.revokeObjectURL(found.preview);
		drafts = drafts.filter((d) => d.id !== id);
	}

	function clearDrafts() {
		for (const d of drafts) URL.revokeObjectURL(d.preview);
		drafts = [];
	}

	async function uploadQueued() {
		if (!drafts.length || media.uploading) return;
		media.error = '';
		media.uploading = true;

		try {
			const created = await upload(
				drafts.map((d) => d.file),
				{
					of: productId?.trim() || undefined,
					pr: protectedUpload,
					admin: adminUpload
				}
			);
			const urls = created.map((m) => cardUrl(m));
			form.photos = Array.from(new Set([...(form.photos ?? []), ...urls]));
			clearDrafts();
			await onMediaUploaded?.(created);
		} catch (err) {
			media.error = err instanceof Error ? err.message : 'Upload failed';
		} finally {
			media.uploading = false;
		}
	}

	function onDrop(e: DragEvent) {
		e.preventDefault();
		media.dragging = false;
		queueFiles(e.dataTransfer?.files ?? null);
	}

	function onFileChange(e: Event) {
		const input = e.currentTarget as HTMLInputElement;
		queueFiles(input.files);
		input.value = '';
	}

	onDestroy(clearDrafts);
</script>

<div class="grid grid-cols-1 gap-3 sm:grid-cols-2">
	<Input id={`${prefix}-sku`} bind:value={form.sku} placeholder="SKU (optional)" />
	<Input id={`${prefix}-name`} bind:value={form.name} placeholder="Product name" />
	<Input id={`${prefix}-desc`} bind:value={form.description} placeholder="Description" />
	<Input id={`${prefix}-price`} bind:value={form.price} placeholder="Price (e.g. 499.0000)" />
	<Input
		id={`${prefix}-commission`}
		bind:value={form.commission}
		type="number"
		placeholder="Commission"
	/>
</div>

{#if showMedia}
	<div class="mt-4 flex flex-col gap-4 border-t border-zinc-800 pt-4">
		<div class="flex flex-col gap-2">
			<p class="text-sm font-medium">Variants</p>
			<div class="flex gap-2">
				<Input
					id={`${prefix}-variant`}
					bind:value={media.variantInput}
					onkeydown={(e: KeyboardEvent) => {
						if (e.key === 'Enter') {
							e.preventDefault();
							addVariant();
						}
					}}
					placeholder="Add variant (e.g. XL, Red)"
				/>
				<Button type="button" onclick={addVariant}>Add</Button>
			</div>
			{#if (form.variants?.length ?? 0) > 0}
				<div class="flex flex-wrap gap-2 pt-1">
					{#each form.variants ?? [] as variant (variant)}
						<span class="flex items-center gap-2 rounded bg-zinc-800 px-2.5 py-1 text-xs">
							{variant}
							<button
								type="button"
								aria-label={`Remove ${variant}`}
								class="text-zinc-400 hover:text-zinc-100"
								onclick={() => removeVariant(variant)}
							>
								×
							</button>
						</span>
					{/each}
				</div>
			{/if}
		</div>

		<div class="flex flex-col gap-2">
			<div class="flex flex-wrap items-center justify-between gap-2">
				<p class="text-sm font-medium">Photos</p>
				<div class="flex items-center gap-3 text-xs text-zinc-300">
					<label class="inline-flex items-center gap-1.5">
						<input type="checkbox" bind:checked={protectedUpload} class="accent-sky-500" />
						<span>protected (pr)</span>
					</label>
					{#if drafts.length > 0}
						<Button type="button" onclick={clearDrafts} disabled={media.uploading}>Clear</Button>
						<Button type="button" onclick={uploadQueued} disabled={media.uploading}>
							{media.uploading ? 'Uploading...' : `Upload (${drafts.length})`}
						</Button>
					{/if}
				</div>
			</div>

			{#if media.error}
				<p class="text-xs text-red-400">{media.error}</p>
			{/if}

			<div
				role="region"
				aria-label="Photo dropzone"
				ondragover={(e) => {
					e.preventDefault();
					media.dragging = true;
				}}
				ondragleave={() => (media.dragging = false)}
				ondrop={onDrop}
				class={`rounded-lg border border-dashed p-4 text-xs transition ${
					media.dragging ? 'border-sky-400 bg-sky-500/10' : 'border-zinc-700 bg-zinc-950/60'
				}`}
			>
				<input
					bind:this={fileInput}
					type="file"
					accept="image/*"
					multiple
					onchange={onFileChange}
					class="hidden"
				/>

				{#if drafts.length === 0}
					<div class="flex flex-col items-center justify-center gap-2 py-3 text-center">
						<p class="text-zinc-300">Drag &amp; drop photos here, or browse</p>
						<Button type="button" onclick={() => fileInput?.click()}>Browse files</Button>
					</div>
				{:else}
					<div class="flex flex-wrap items-center gap-2.5">
						{#each drafts as d (d.id)}
							<div
								class="relative h-20 w-20 overflow-hidden rounded-lg border border-zinc-700 bg-zinc-900"
							>
								<img src={d.preview} alt={d.file.name} class="h-full w-full object-cover" />
								<button
									type="button"
									aria-label={`Remove ${d.file.name}`}
									onclick={() => removeDraft(d.id)}
									class="absolute top-1 right-1 rounded bg-black/75 px-1.5 py-0.5 text-[11px] text-white"
								>
									×
								</button>
							</div>
						{/each}
						<button
							type="button"
							aria-label="Add more photos"
							onclick={() => fileInput?.click()}
							class="flex h-20 w-20 items-center justify-center rounded-lg border border-dashed border-zinc-600 bg-zinc-900 text-2xl text-zinc-300 hover:border-sky-400 hover:text-sky-300"
						>
							+
						</button>
					</div>
				{/if}
			</div>

			{#if (form.photos?.length ?? 0) > 0}
				<div class="grid grid-cols-4 gap-2 pt-2">
					{#each form.photos ?? [] as src (src)}
						<div class="group relative">
							{#if isImage(src
									.split('?')[0]
									.slice(src
											.split('?')[0]
											.lastIndexOf('.'))) || src.startsWith('blob:') || src.includes('/view?')}
								<img {src} alt="Product photo" class="h-20 w-full rounded object-cover" />
							{:else}
								<div
									class="flex h-20 w-full items-center justify-center rounded bg-zinc-800 text-xs text-zinc-300"
								>
									file
								</div>
							{/if}
							<button
								type="button"
								aria-label="Remove photo"
								onclick={() => removePhoto(src)}
								class="absolute top-1 right-1 rounded bg-black/70 px-1.5 py-0.5 text-xs text-white"
							>
								×
							</button>
						</div>
					{/each}
				</div>
			{/if}
		</div>
	</div>
{/if}
