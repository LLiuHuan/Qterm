<script setup>
defineProps({ name: { type: String, default: "terminal" } });
const paths = {
  hosts: ["M4 4h16v6H4zM4 14h16v6H4zM7 7h.01M7 17h.01M11 7h6M11 17h6"],
  terminal: ["M4 5h16v14H4zM8 9l3 3-3 3M13 15h3"],
  files: ["M3 7h7l2-3h9v15H3zM3 8h18"],
  desktop: ["M3 4h18v13H3zM8 21h8M12 17v4"],
  key: ["M14 4a6 6 0 1 1-5 9L3 19v3h3v-3h3l3-3M17 7h.01"],
  command: ["M8 7l-4 5 4 5M16 7l4 5-4 5M14 4l-4 16"],
};
</script>
<template>
  <svg
    class="qt-product-icon"
    viewBox="0 0 24 24"
    fill="none"
    stroke="currentColor"
    stroke-width="1.4"
    stroke-linecap="round"
    stroke-linejoin="round"
    aria-hidden="true"
  >
    <path v-for="(d, i) in paths[name] || paths.terminal" :key="i" :d="d" />
  </svg>
</template>
