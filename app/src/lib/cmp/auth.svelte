<script lang="ts">
	import { onMount } from 'svelte';
	import { auth } from '#lib/global.ts';
	import Core from './core.svelte';
	import Magic from './magic.svelte';
	import Dev from './dev.svelte';

	const sUrl = import.meta.env.VITE_API_URL;
	let amode = $state<'core' | 'magic' | 'dev'>('core');
	let checking = $state(true);
	let addPass = $state(false);
	let skipped = $state(false);
	let newpass = $state('');
	let err = $state('');

	const inp =
		'w-full rounded-lg border border-zinc-700 bg-zinc-800 px-3 py-2 text-sm text-zinc-100 placeholder-zinc-500 outline-none focus:border-zinc-500';
	const btn =
		'w-full rounded-lg bg-zinc-100 py-2 text-sm font-medium text-zinc-900 hover:bg-white';
	const tab = 'flex-1 rounded-lg py-1.5 text-xs font-medium';
	const tabOn = 'bg-zinc-100 text-zinc-900';
	const tabOff = 'bg-transparent text-zinc-100 hover:bg-zinc-700';

	async function me(): Promise<{ providers?: string[] } | null> {
		const res = await fetch(`${sUrl}/me`, { method: 'GET', credentials: 'include' });
		return res.ok ? await res.json() : null;
	}

	async function checkPrompt() {
		const m = await me();
		if (m && !(m.providers ?? []).includes('email+password')) {
			addPass = true;
		}
	}

	async function doAddPass() {
		if (!newpass) return;
		err = '';
		const res = await fetch(`${sUrl}/pass/add`, {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			credentials: 'include',
			body: JSON.stringify({ new: newpass })
		});
		const body = await res.json().catch(() => null);
		if (!res.ok) {
			err = body?.error ?? `failed (${res.status})`;
			return;
		}
		addPass = false;
	}

	async function doLogout() {
		await fetch(`${sUrl}/logout`, { method: 'POST', credentials: 'include' });
		$auth = false;
	}

	onMount(async () => {
		$auth = !!(await me());
		checking = false;
	});

	// any login from the child components triggers the prompt check
	$effect(() => {
		if ($auth && !checking && !addPass && !skipped) checkPrompt();
	});
</script>

{#if !checking && $auth}
	<div class="fixed bottom-4 right-4 z-100">
		<button
			onclick={doLogout}
			class="rounded-lg border border-zinc-700 bg-zinc-900 px-3 py-1.5 text-xs text-zinc-300 shadow-lg hover:bg-zinc-800"
		>
			logout
		</button>
	</div>
{/if}

{#if !checking && addPass}
	<div class="fixed inset-0 z-100 flex items-center justify-center bg-black/60 p-4">
		<div class="w-full max-w-xs rounded-xl border border-zinc-700/50 bg-zinc-900 p-6 shadow-xl">
			<p class="mb-1 text-center text-sm font-semibold text-zinc-100">Add a password?</p>
			<p class="mb-4 text-center text-[11px] text-zinc-400">
				You signed in with a provider. Set a password so you can also log in with email.
			</p>
			<div class="flex flex-col gap-3">
				<input bind:value={newpass} type="password" placeholder="new password" class={inp} />
				{#if err}
					<p class="text-xs text-red-400">{err}</p>
				{/if}
				<button class={btn} onclick={doAddPass}>set password</button>
				<button
					class="text-center text-xs text-zinc-500 hover:text-zinc-300"
					onclick={() => {
						skipped = true;
						addPass = false;
					}}>skip for now</button
				>
			</div>
		</div>
	</div>
{:else if !checking && !$auth}
	<div class="fixed inset-0 z-100 flex items-center justify-center bg-black/60 p-4">
		<div class="w-full max-w-xs rounded-xl border border-zinc-700/50 bg-zinc-900 p-6 shadow-xl">
			<div class="mb-4 flex gap-1 rounded-lg bg-zinc-800 p-1">
				<button
					type="button"
					class={`${tab} ${amode === 'core' ? tabOn : tabOff}`}
					onclick={() => (amode = 'core')}>core</button
				>
				<button
					type="button"
					class={`${tab} ${amode === 'magic' ? tabOn : tabOff}`}
					onclick={() => (amode = 'magic')}>magic</button
				>
				<button
					type="button"
					class={`${tab} ${amode === 'dev' ? tabOn : tabOff}`}
					onclick={() => (amode = 'dev')}>dev</button
				>
			</div>

			{#if amode === 'core'}
				<Core />
			{:else if amode === 'magic'}
				<Magic />
			{:else}
				<Dev />
			{/if}
		</div>
	</div>
{/if}
