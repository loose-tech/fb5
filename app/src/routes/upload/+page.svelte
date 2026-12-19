<script lang="ts">
	import { onDestroy, onMount } from 'svelte';

	const sUrl = import.meta.env.VITE_API_URL;

	type VaultState = 'public' | 'protected' | 'useronly';

	type MetadataRow = {
		file_id: string;
		name: string;
		uploadedDate: string;
		ext: string;
		url: string;
		blob: string;
		state: VaultState;
		user?: string;
	};

	type ViewResult = {
		file_id: string;
		display_name: string;
		status: 'pending' | 'clean' | 'insecure';
		url: string;
		download_url: string;
		warning?: string;
	};

	type UploadStatusPayload = {
		upload_id: string;
		file_id?: string;
		name: string;
		status: 'pending' | 'clean' | 'insecure';
		state: VaultState;
		error?: string;
		meta?: MetadataRow;
	};

	type QueueItem = {
		id: string;
		file: File;
		preview: string;
		state: VaultState;
		status: 'queued' | 'uploading' | 'pending' | 'clean' | 'insecure' | 'error';
		fileId?: string;
		url?: string;
		downloadUrl?: string;
		warning?: string;
		error?: string;
	};

	type DisplayCard = {
		id: string;
		uploadId?: string;
		name: string;
		ext: string;
		state: VaultState;
		status: 'pending' | 'clean' | 'insecure';
		uploadedDate: string;
		url: string;
		downloadUrl: string;
		warning?: string;
		error?: string;
	};

	let files = $state<MetadataRow[]>([]);
	let resolvedViews = $state<Record<string, ViewResult>>({});
	let trackedUploads = $state<Record<string, DisplayCard>>({});
	let pending = $state<QueueItem[]>([]);
	let error = $state('');
	let uploading = $state(false);
	let dragging = $state(false);
	let defaultState = $state<VaultState>('useronly');
	let viewState = $state<VaultState>('useronly');

	const imageExts = new Set(['.png', '.jpg', '.jpeg', '.webp']);
	const activePolls = new Map<string, number>();

	function stopAllPolls() {
		for (const timer of activePolls.values()) {
			window.clearTimeout(timer);
		}
		activePolls.clear();
	}

	function enqueue(fileList: FileList | null) {
		if (!fileList) return;
		const next: QueueItem[] = [];
		for (const file of fileList) {
			next.push({
				id: crypto.randomUUID(),
				file,
				preview: URL.createObjectURL(file),
				state: defaultState,
				status: 'queued'
			});
		}
		pending = [...pending, ...next];
	}

	function removeQueued(id: string) {
		const item = pending.find((p) => p.id === id);
		if (item) URL.revokeObjectURL(item.preview);
		pending = pending.filter((p) => p.id !== id);
	}

	function updateQueueItem(id: string, patch: Partial<QueueItem>) {
		pending = pending.map((item) => (item.id === id ? { ...item, ...patch } : item));
	}

	async function hydrateViews(rows: MetadataRow[]) {
		const nextViews: Record<string, ViewResult> = {};
		await Promise.all(
			rows.map(async (row) => {
				if (row.state === 'public' && row.url) {
					nextViews[row.file_id] = {
						file_id: row.file_id,
						display_name: row.name,
						status: 'clean',
						url: row.url,
						download_url: row.url
					};
					return;
				}
				const res = await fetch(`${sUrl}/view?id=${encodeURIComponent(row.file_id)}`, {
					credentials: 'include'
				});
				if (res.ok) {
					const view: ViewResult = await res.json();
					nextViews[row.file_id] = view;
				}
			})
		);
		resolvedViews = nextViews;
	}

	async function loadFiles() {
		error = '';
		const res = await fetch(`${sUrl}/view?state=${viewState}`, {
			credentials: 'include'
		});
		if (!res.ok) {
			const body = await res.json().catch(() => null);
			error = body?.error ?? `list failed: ${res.status}`;
			files = [];
			return;
		}
		const rows: MetadataRow[] = await res.json();
		files = rows;
		await hydrateViews(rows);
	}

	async function pollUploadStatus(uploadId: string, attempt = 0) {
		if (attempt > 20) return;
		try {
			const res = await fetch(`${sUrl}/upload/status?id=${encodeURIComponent(uploadId)}`, {
				credentials: 'include'
			});
			if (!res.ok) return;
			const payload: UploadStatusPayload = await res.json();

			const existing = trackedUploads[uploadId];
			const card: DisplayCard = {
				id: payload.file_id || existing?.id || uploadId,
				uploadId,
				name: payload.name || existing?.name || 'untitled',
				ext: payload.meta?.ext || existing?.ext || '',
				state: payload.state || existing?.state || 'useronly',
				status: payload.status || 'pending',
				uploadedDate: payload.meta?.uploadedDate || existing?.uploadedDate || new Date().toISOString(),
				url: payload.meta?.url || existing?.url || '',
				downloadUrl: existing?.downloadUrl || '',
				error: payload.error || ''
			};

			if (card.id && card.status === 'clean' && card.state !== 'public') {
				const vRes = await fetch(`${sUrl}/view?id=${encodeURIComponent(card.id)}`, {
					credentials: 'include'
				});
				if (vRes.ok) {
					const view: ViewResult = await vRes.json();
					resolvedViews = { ...resolvedViews, [card.id]: view };
					card.url = view.url;
					card.downloadUrl = view.download_url;
					card.warning = view.warning;
				}
			}

			trackedUploads = { ...trackedUploads, [uploadId]: card };
			updateQueueItem(uploadId, {
				status: payload.status,
				fileId: payload.file_id,
				url: card.url,
				downloadUrl: card.downloadUrl,
				error: payload.error
			});

			if (payload.status === 'pending') {
				const delay = Math.min(2000, 300 * Math.pow(1.25, attempt));
				const timer = window.setTimeout(() => {
					activePolls.delete(uploadId);
					void pollUploadStatus(uploadId, attempt + 1);
				}, delay);
				activePolls.set(uploadId, timer);
			} else if (payload.status === 'clean') {
				await loadFiles();
			}
		} catch {
			// Ignore transient polling errors during unmount/navigation
		}
	}

	async function uploadOne(item: QueueItem) {
		updateQueueItem(item.id, { status: 'uploading', error: undefined });
		trackedUploads = {
			...trackedUploads,
			[item.id]: {
				id: item.id,
				uploadId: item.id,
				name: item.file.name,
				ext: item.file.name.includes('.') ? `.${item.file.name.split('.').pop()?.toLowerCase()}` : '',
				state: item.state,
				status: 'pending',
				uploadedDate: new Date().toISOString(),
				url: item.preview,
				downloadUrl: ''
			}
		};

		const mime = item.file.type || 'application/octet-stream';
		const query = new URLSearchParams({
			name: item.file.name,
			public: String(item.state === 'public'),
			state: item.state,
			upload_id: item.id
		});

		const res = await fetch(`${sUrl}/upload?${query.toString()}`, {
			method: 'POST',
			credentials: 'include',
			headers: { 'Content-Type': mime },
			body: item.file
		});

		const body = await res.json().catch(() => null);
		if (!res.ok) {
			const msg = body?.error ?? `${item.file.name}: upload failed (${res.status})`;
			updateQueueItem(item.id, { status: 'error', error: msg });
			trackedUploads = {
				...trackedUploads,
				[item.id]: {
					...trackedUploads[item.id],
					status: 'insecure',
					error: msg
				}
			};
			error = msg;
			return;
		}

		const view = body?.view as ViewResult | undefined;
		const meta = body?.meta as MetadataRow | undefined;
		const finalStatus = (body?.status ?? view?.status ?? 'pending') as DisplayCard['status'];
		const fileId = meta?.file_id || view?.file_id || item.id;

		if (view) {
			resolvedViews = { ...resolvedViews, [fileId]: view };
		}

		trackedUploads = {
			...trackedUploads,
			[item.id]: {
				id: fileId,
				uploadId: item.id,
				name: meta?.name || item.file.name,
				ext: meta?.ext || trackedUploads[item.id]?.ext || '',
				state: meta?.state || item.state,
				status: finalStatus,
				uploadedDate: meta?.uploadedDate || new Date().toISOString(),
				url: view?.url || meta?.url || '',
				downloadUrl: view?.download_url || '',
				warning: view?.warning,
				error: body?.error || ''
			}
		};

		updateQueueItem(item.id, {
			status: finalStatus,
			fileId,
			url: view?.url || meta?.url,
			downloadUrl: view?.download_url,
			warning: view?.warning
		});

		void pollUploadStatus(item.id);
	}

	async function sendAll() {
		if (pending.length === 0) return;
		error = '';
		uploading = true;
		const batch = [...pending];
		try {
			const concurrency = 4;
			let idx = 0;
			async function worker() {
				while (idx < batch.length) {
					const item = batch[idx++];
					await uploadOne(item);
					URL.revokeObjectURL(item.preview);
				}
			}
			await Promise.all(Array.from({ length: Math.min(concurrency, batch.length) }, worker));
			pending = [];
			await loadFiles();
		} finally {
			uploading = false;
		}
	}

	function onDrop(e: DragEvent) {
		dragging = false;
		enqueue(e.dataTransfer?.files ?? null);
	}

	const mergedCards = $derived.by<DisplayCard[]>(() => {
		const map = new Map<string, DisplayCard>();

		for (const f of files) {
			const view = resolvedViews[f.file_id];
			map.set(f.file_id, {
				id: f.file_id,
				name: f.name,
				ext: f.ext,
				state: f.state,
				status: view?.status ?? 'clean',
				uploadedDate: f.uploadedDate,
				url: view?.url || f.url || '',
				downloadUrl: view?.download_url || f.url || '',
				warning: view?.warning
			});
		}

		for (const card of Object.values(trackedUploads)) {
			if (card.state !== viewState) continue;
			const key = card.id || card.uploadId || card.name;
			const prev = map.get(key);
			map.set(key, {
				...prev,
				...card,
				url: card.url || prev?.url || '',
				downloadUrl: card.downloadUrl || prev?.downloadUrl || ''
			});
		}

		return Array.from(map.values());
	});

	function badgeClass(status: DisplayCard['status']) {
		if (status === 'clean') return 'bg-emerald-500/15 text-emerald-700 border-emerald-500/30';
		if (status === 'pending') return 'bg-amber-500/15 text-amber-700 border-amber-500/30';
		return 'bg-rose-500/15 text-rose-700 border-rose-500/30';
	}

	function formatDate(raw: string) {
		const d = new Date(raw);
		return Number.isNaN(d.getTime()) ? raw : d.toLocaleDateString();
	}

	onMount(loadFiles);
	onDestroy(stopAllPolls);
</script>

<div class="mx-auto flex max-w-6xl flex-col gap-5 p-5">
	<!-- 1. Upload Zone -->
	<div
		role="region"
		aria-label="File upload dropzone"
		class="rounded-xl border-2 border-dashed p-6 text-center transition {dragging
			? 'border-blue-500 bg-blue-500/10'
			: 'border-slate-300 bg-slate-50/60'}"
		ondragover={(e) => {
			e.preventDefault();
			dragging = true;
		}}
		ondragleave={() => (dragging = false)}
		ondrop={(e) => {
			e.preventDefault();
			onDrop(e);
		}}
	>
		<p class="text-sm font-semibold text-slate-800">
			Drag &amp; drop files here or choose files (PNG, JPG, WEBP, PDF)
		</p>
		<input
			type="file"
			multiple
			class="mx-auto mt-3 block text-sm text-slate-600"
			onchange={(e) => {
				const input = e.currentTarget as HTMLInputElement;
				enqueue(input.files);
				input.value = '';
			}}
		/>
		<div class="mt-3 flex flex-wrap items-center justify-center gap-3 text-xs text-slate-700">
			<label class="inline-flex items-center gap-2">
				<span class="font-medium">Default visibility:</span>
				<select bind:value={defaultState} class="rounded-md border border-slate-300 bg-white px-2.5 py-1">
					<option value="useronly">useronly (bound to my account)</option>
					<option value="protected">protected (signed for logged-in users)</option>
					<option value="public">public (open CDN)</option>
				</select>
			</label>
		</div>
	</div>

	<!-- 2. Staging Queue with Per-File Visibility -->
	{#if pending.length > 0}
		<div class="flex flex-col gap-3 rounded-xl border border-slate-200 bg-white p-4 shadow-sm">
			<div class="flex items-center justify-between">
				<span class="text-sm font-semibold text-slate-800">Ready to upload ({pending.length})</span>
				<button
					type="button"
					disabled={uploading}
					class="rounded-lg bg-blue-600 px-3.5 py-1.5 text-xs font-medium text-white hover:bg-blue-700 disabled:opacity-50"
					onclick={sendAll}
				>
					{uploading ? 'Uploading...' : `Upload ${pending.length} file${pending.length > 1 ? 's' : ''}`}
				</button>
			</div>

			<div class="grid grid-cols-1 gap-2 sm:grid-cols-2">
				{#each pending as p (p.id)}
					<div class="flex items-center justify-between gap-3 rounded-lg border border-slate-200 p-2.5 text-xs">
						<div class="flex min-w-0 items-center gap-2.5">
							{#if p.file.type.startsWith('image/')}
								<img src={p.preview} alt={p.file.name} class="h-11 w-11 shrink-0 rounded-md object-cover" />
							{:else}
								<div class="flex h-11 w-11 shrink-0 items-center justify-center rounded-md bg-slate-100 font-semibold text-slate-600">
									FILE
								</div>
							{/if}
							<div class="min-w-0">
								<p class="truncate font-medium text-slate-800">{p.file.name}</p>
								<p class="text-[11px] text-slate-500">{p.status} · {p.id.slice(0, 8)}</p>
							</div>
						</div>

						<div class="flex shrink-0 items-center gap-1.5">
							<select
								value={p.state}
								disabled={uploading}
								onchange={(e) =>
									updateQueueItem(p.id, {
										state: (e.currentTarget as HTMLSelectElement).value as VaultState
									})}
								class="rounded border border-slate-300 bg-white px-2 py-1 text-[11px]"
							>
								<option value="useronly">useronly</option>
								<option value="protected">protected</option>
								<option value="public">public</option>
							</select>
							<button
								type="button"
								disabled={uploading}
								onclick={() => removeQueued(p.id)}
								class="rounded px-1.5 py-1 text-slate-400 hover:bg-slate-100 hover:text-slate-700"
								aria-label="Remove file"
							>
								✕
							</button>
						</div>
					</div>
				{/each}
			</div>
		</div>
	{/if}

	{#if error}
		<p class="rounded-lg border border-rose-500/30 bg-rose-500/10 px-3.5 py-2.5 text-sm text-rose-700">
			{error}
		</p>
	{/if}

	<!-- 3. Filter Bar -->
	<div class="flex items-center justify-between gap-2 text-sm">
		<div class="flex items-center gap-2">
			<span class="font-semibold text-slate-800">Vault Gallery:</span>
			<select
				bind:value={viewState}
				onchange={loadFiles}
				class="rounded-lg border border-slate-300 bg-white px-2.5 py-1.5 text-xs font-medium"
			>
				<option value="useronly">useronly (my files)</option>
				<option value="protected">protected</option>
				<option value="public">public</option>
			</select>
		</div>
		<button
			type="button"
			onclick={loadFiles}
			class="rounded-lg border border-slate-300 bg-white px-3 py-1.5 text-xs font-medium text-slate-700 hover:bg-slate-50"
		>
			Refresh
		</button>
	</div>

	<!-- 4. Gallery Grid (Shows Live Redis Upload Status + Finalized Files) -->
	<div class="grid grid-cols-2 gap-3.5 sm:grid-cols-3 md:grid-cols-4">
		{#each mergedCards as f (f.uploadId ?? f.id)}
			<div class="flex flex-col justify-between gap-2 rounded-xl border border-slate-200 bg-white p-2.5 shadow-sm transition hover:border-blue-400">
				<div class="flex flex-col gap-2">
					{#if f.url && imageExts.has(f.ext.toLowerCase()) && f.status !== 'insecure'}
						<a href={f.url} target="_blank" rel="noreferrer" class="group block overflow-hidden rounded-lg bg-slate-100">
							<img
								src={f.url}
								alt={f.name}
								class="h-32 w-full object-cover transition duration-200 group-hover:scale-[1.02]"
							/>
						</a>
					{:else}
						<div class="flex h-32 w-full flex-col items-center justify-center rounded-lg bg-slate-100 text-slate-500">
							<span class="text-xl font-bold">{f.ext ? f.ext.slice(1).toUpperCase() : 'FILE'}</span>
							<span class="mt-1 text-[10px] uppercase tracking-wide">{f.status}</span>
						</div>
					{/if}

					<div class="flex items-start justify-between gap-1.5">
						<span class="truncate text-xs font-semibold text-slate-800" title={f.name}>
							{f.name}
						</span>
						<span class="shrink-0 rounded-full border px-1.5 py-0.5 text-[10px] font-medium {badgeClass(f.status)}">
							{f.status}
						</span>
					</div>
				</div>

				<div class="flex items-center justify-between border-t border-slate-100 pt-1.5 text-[10px] text-slate-500">
					<span>{f.state} · {formatDate(f.uploadedDate)}</span>
					<div class="flex items-center gap-2">
						{#if f.url && f.status === 'clean'}
							<a href={f.url} target="_blank" rel="noreferrer" class="font-medium text-blue-600 hover:underline">
								view
							</a>
						{/if}
						{#if f.downloadUrl && f.status === 'clean'}
							<a href={f.downloadUrl} class="font-medium text-slate-700 hover:underline">
								save
							</a>
						{/if}
					</div>
				</div>

				{#if f.warning}
					<p class="rounded bg-amber-50 px-2 py-1 text-[10px] text-amber-700">{f.warning}</p>
				{/if}
				{#if f.error}
					<p class="rounded bg-rose-50 px-2 py-1 text-[10px] text-rose-700">{f.error}</p>
				{/if}
			</div>
		{:else}
			<p class="col-span-full rounded-xl border border-dashed border-slate-200 p-8 text-center text-sm text-slate-500">
				No files in this view yet.
			</p>
		{/each}
	</div>
</div>
