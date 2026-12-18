<script lang="ts">
	import Button from '#lib/cmp/button.svelte';
	import Input from '#cmp/input.svelte';
	import { uploadPhotos, type ProductUpdateBody } from '#lib/products.ts';

	let {
		form = $bindable(),
		prefix,
		productId,
		showMedia = true
	}: {
		form: Pick<ProductUpdateBody, 'sku' | 'name' | 'description' | 'price' | 'commission'> &
			Partial<Pick<ProductUpdateBody, 'variants' | 'photos'>>;
		prefix: string;
		productId?: string;
		showMedia?: boolean;
	} = $props();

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

	async function handleFiles(fileList: FileList | File[]) {
		const incoming = Array.from(fileList).filter((f) => f.type.startsWith('image/'));
		if (!incoming.length) return;

		media.error = '';
		media.uploading = true;
		const { res, previews } = await uploadPhotos(productId ?? 'draft', incoming);
		media.uploading = false;

		if (!res.success && res.status !== 0) {
			media.error = res.error ?? `Upload failed (${res.status})`;
		}
		form.photos = [...(form.photos ?? []), ...previews];
	}

	function onDrop(e: DragEvent) {
		e.preventDefault();
		media.dragging = false;
		if (e.dataTransfer?.files) void handleFiles(e.dataTransfer.files);
	}

	function onFileChange(e: Event) {
		const input = e.currentTarget as HTMLInputElement;
		if (!input.files) return;
		void handleFiles(input.files);
		input.value = '';
	}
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
			<p class="text-sm font-medium">Photos</p>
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
				class={`flex flex-col items-center justify-center gap-2 rounded-lg border border-dashed p-5 text-center text-xs ${
					media.dragging ? 'border-zinc-300 bg-zinc-800/80' : 'border-zinc-700 bg-zinc-950/60'
				}`}
			>
				<p class="text-zinc-300">
					{media.uploading ? 'Uploading...' : 'Drag & drop photos here, or pick files'}
				</p>
				<input
					type="file"
					accept="image/*"
					multiple
					onchange={onFileChange}
					class="text-xs text-zinc-400"
				/>
			</div>

			{#if (form.photos?.length ?? 0) > 0}
				<div class="grid grid-cols-4 gap-2 pt-2">
					{#each form.photos ?? [] as src (src)}
						<div class="group relative">
							<img {src} alt="Product photo" class="h-20 w-full rounded object-cover" />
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
