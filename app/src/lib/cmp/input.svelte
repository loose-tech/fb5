<script lang="ts">
	import type { HTMLInputAttributes, HTMLInputTypeAttribute } from 'svelte/elements';

	interface Props extends HTMLInputAttributes {
		id: string;
		type?: HTMLInputTypeAttribute;
		label?: string;
		labelClass?: string;
	}

	let {
		id,
		label,
		labelClass,
		value = $bindable(),
		type = 'text',
		class: cls,
		...rest
	}: Props = $props();


</script>

<div class="flex w-full flex-col">
	{#if label !== undefined}
		<label class="text-[10px] {labelClass}" for={id}>{label}</label>
	{/if}
	<input {id} type={type} {...rest} bind:value class="bg-red-500 {cls}" />
</div>
