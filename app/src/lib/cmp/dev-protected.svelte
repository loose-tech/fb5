<script lang="ts">
	import { onMount, type Snippet } from 'svelte';
	import Button from '#cmp/button.svelte';
	import { admin } from '#lib/global.ts';
	import { adminSign } from '#lib/api.ts';
	import { signNonce, STORAGE_KEY } from '#lib/admin.ts';

	let privKey = $state('');
	let msg = $state('');
	let busy = $state(false);
	let isAdmin = $derived($admin);

	const inp =
		'w-full rounded-lg border border-zinc-700 bg-zinc-800 px-3 py-2 text-sm text-zinc-100 placeholder-zinc-500 outline-none focus:border-zinc-500';
	const btn =
		'w-full rounded-lg bg-zinc-100 py-2 text-sm font-medium text-zinc-900 hover:bg-white disabled:opacity-50';

	let { children }: { children: Snippet } = $props();

	onMount(() => {
		const saved = localStorage.getItem(STORAGE_KEY);
		if (saved) privKey = saved;
		if (privKey.trim()) {
			void loginWithKey();
		}
	});

	async function loginWithKey() {
		const trimmed = privKey.trim();
		if (!trimmed || busy) {
			msg = 'paste your key first';
			return;
		}
		busy = true;
		msg = '';
		try {
			localStorage.setItem(STORAGE_KEY, trimmed);
			const nonce = crypto.randomUUID();
			const sig = await signNonce(trimmed, nonce);

			const res = await adminSign({ nonce, sig });
			if (!res.success) {
				$admin = false;
				msg = res.error ?? `failed (${res.status})`;
				return;
			}

			const data = res.payload?.data as { isAdmin?: boolean } | undefined;
			$admin = data?.isAdmin ?? true;
			msg = $admin ? 'verified' : 'not admin';
		} catch (err) {
			$admin = false;
			msg = err instanceof Error ? err.message : 'sign error';
		} finally {
			busy = false;
		}
	}
</script>

{#if !busy}
	{#if !isAdmin}
		<p class="mb-4 text-center text-lg font-semibold text-zinc-100">Admin</p>

		<div class="flex flex-col gap-3">
			<textarea
				bind:value={privKey}
				rows={3}
				placeholder="paste ssh-ed25519 private key or base64 seed"
				autocomplete="off"
				class={inp}></textarea>
			<Button type="button" class={btn} disabled={busy} onclick={loginWithKey}>
				{busy ? 'verifying...' : 'login'}
			</Button>
			{#if msg}
				<p class="text-xs text-zinc-400">{msg}</p>
			{/if}
		</div>
	{:else}
		{@render children()}
	{/if}
{/if}
