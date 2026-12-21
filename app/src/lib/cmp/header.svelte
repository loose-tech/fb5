<script lang="ts">
	import { post } from '#lib/api.ts';
	import { auth } from '#lib/global.ts';
	import Button from './button.svelte';

	async function logout() {
		await post('/logout', null);
		$auth = false;
	}
</script>

<div class="flex h-15 w-full justify-end bg-green-700">
	{#if $auth}
		<Button onclick={logout}>Logout</Button>
	{/if}
</div>
