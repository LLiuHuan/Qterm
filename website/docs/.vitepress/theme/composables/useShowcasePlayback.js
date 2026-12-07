import { computed, onMounted, onUnmounted, ref } from "vue";

export function useShowcasePlayback(root, advance, interval = 400) {
  const paused = ref(false),
    reduced = ref(false),
    visible = ref(false),
    elapsed = ref(0),
    focused = ref(false);
  const playing = computed(
    () => visible.value && !paused.value && !reduced.value && !focused.value,
  );
  let timer, observer, media;
  function stop() {
    clearInterval(timer);
    timer = undefined;
  }
  function reconcile() {
    stop();
    if (playing.value && !document.hidden)
      timer = setInterval(() => {
        elapsed.value += interval;
        advance(elapsed.value);
      }, interval);
  }
  function reset() {
    elapsed.value = 0;
    reconcile();
  }
  function toggle() {
    paused.value = !paused.value;
    focused.value = false;
    reconcile();
  }
  function resume() {
    paused.value = false;
    focused.value = false;
    reconcile();
  }
  function focusIn() {
    focused.value = true;
    reconcile();
  }
  function focusOut(event) {
    if (!root.value?.contains(event.relatedTarget)) {
      focused.value = false;
      reconcile();
    }
  }
  function motion() {
    reduced.value = media.matches;
    reconcile();
  }
  onMounted(() => {
    media = matchMedia("(prefers-reduced-motion: reduce)");
    reduced.value = media.matches;
    observer = new IntersectionObserver(
      (entries) => {
        visible.value = entries.some((e) => e.isIntersecting);
        reconcile();
      },
      { threshold: 0.2 },
    );
    observer.observe(root.value);
    media.addEventListener("change", motion);
    document.addEventListener("visibilitychange", reconcile);
    root.value.addEventListener("focusin", focusIn);
    root.value.addEventListener("focusout", focusOut);
  });
  onUnmounted(() => {
    stop();
    observer?.disconnect();
    media?.removeEventListener("change", motion);
    document.removeEventListener("visibilitychange", reconcile);
    root.value?.removeEventListener("focusin", focusIn);
    root.value?.removeEventListener("focusout", focusOut);
  });
  return { paused, reduced, playing, elapsed, reset, toggle, resume };
}
