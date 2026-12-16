<script lang="ts">
	import { auth } from '#lib/global.ts';

	const sUrl = import.meta.env.VITE_API_URL;
	let mode = $state<'login' | 'signup'>('login');
	let view = $state<'form' | 'forgot'>('form');
	let email = $state('');
	let pass = $state('');
	let link = $state('');
	let fstep = $state<'send' | 'sent'>('send');
	let err = $state('');
	let info = $state('');

	const inp =
		'w-full rounded-lg border border-zinc-700 bg-zinc-800 px-3 py-2 text-sm text-zinc-100 placeholder-zinc-500 outline-none focus:border-zinc-500';
	const btn =
		'w-full rounded-lg bg-zinc-100 py-2 text-sm font-medium text-zinc-900 hover:bg-white';
	const ghost =
		'w-full rounded-lg border border-zinc-700 py-2 text-center text-sm text-zinc-200 hover:bg-zinc-800';

	async function post(path: string, body: Record<string, string>) {
		const res = await fetch(`${sUrl}${path}`, {
			method: 'POST',
			headers: { 'Content-Type': 'application/json' },
			credentials: 'include',
			body: JSON.stringify(body)
		});
		return { ok: res.ok, status: res.status, data: await res.json().catch(() => null) };
	}

	async function submit(e: SubmitEvent) {
		e.preventDefault();
		if (!email || !pass) return;
		err = '';
		const res = await post(`/${mode}`, { email, password: pass });
		if (!res.ok) {
			err = res.data?.error ?? `failed (${res.status})`;
			return;
		}
		pass = '';
		$auth = true;
	}

	async function sendForgot() {
		if (!email) return;
		err = info = '';
		const res = await post('/forgot', { email });
		if (!res.ok) {
			err = res.data?.error ?? `failed (${res.status})`;
			return;
		}
		info = res.data?.message ?? 'link sent';
		if (res.data?.link) link = res.data.link;
		fstep = 'sent';
	}
</script>

{#if view === 'form'}
	<form onsubmit={submit}>
		<p class="mb-4 text-center text-lg font-semibold text-zinc-100">
			{mode === 'login' ? 'Welcome back' : 'Create account'}
		</p>
		<div class="flex flex-col gap-3">
			<input bind:value={email} type="text" placeholder="email" class={inp} />
			<input bind:value={pass} type="password" placeholder="password" class={inp} />
			{#if err}
				<p class="text-xs text-red-400">{err}</p>
			{/if}
			<button type="submit" class={btn}>{mode === 'login' ? 'Login' : 'Signup'}</button>
			<a href={`${sUrl}/auth/google`} class={ghost}>Continue with Google</a>
			{#if info}
				<p class="text-xs text-zinc-400">{info}</p>
			{/if}
		</div>
		<div class="mt-4 flex items-center justify-between text-xs text-zinc-400">
			<button type="button" onclick={() => (mode = mode === 'login' ? 'signup' : 'login')} class="hover:text-zinc-200">
				{mode === 'login' ? 'No account? Sign up' : 'Have an account? Log in'}
			</button>
			<button type="button" onclick={() => (view = 'forgot')} class="text-blue-400 hover:underline">
				forgot password
			</button>
		</div>
	</form>
{:else}
	<p class="mb-1 text-center text-lg font-semibold text-zinc-100">Reset password</p>
	<p class="mb-4 text-center text-[11px] text-zinc-400">
		{fstep === 'send' ? 'send a link to your email' : 'check your email and click the link'}
	</p>
	<div class="flex flex-col gap-3">
		<input bind:value={email} type="text" placeholder="email" class={inp} />
		{#if fstep === 'send'}
			<button type="button" class={btn} onclick={sendForgot}>send link</button>
		{:else}
			{#if link}
				<a href={link} class={ghost} target="_blank">open reset link (dev)</a>
			{/if}
		{/if}
		{#if info}
			<p class="text-xs text-zinc-400">{info}</p>
		{/if}
		{#if err}
			<p class="text-xs text-red-400">{err}</p>
		{/if}
		<button
			type="button"
			onclick={() => {
				view = 'form';
				fstep = 'send';
				link = '';
				info = err = '';
			}}
			class="text-center text-xs text-zinc-500 hover:text-zinc-300">back to login</button
		>
	</div>
{/if}
