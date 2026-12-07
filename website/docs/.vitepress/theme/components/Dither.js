import { R, q, j, ie, de, le, r, d } from "../runtime.js";
const fl = `
attribute vec2 position;
attribute vec2 uv;
varying vec2 vUv;
void main() {
  vUv = uv;
  gl_Position = vec4(position, 0.0, 1.0);
}
`;
const bl = `
precision highp float;

uniform float time;
uniform vec2 resolution;
uniform float waveSpeed;
uniform float waveFrequency;
uniform float waveAmplitude;
uniform vec3 waveColor;
uniform vec2 mousePos;
uniform int enableMouseInteraction;
uniform float mouseRadius;
uniform float colorNum;
uniform float pixelSize;

varying vec2 vUv;

vec4 mod289(vec4 x) { return x - floor(x * (1.0/289.0)) * 289.0; }
vec4 permute(vec4 x) { return mod289(((x * 34.0) + 1.0) * x); }
vec4 taylorInvSqrt(vec4 r) { return 1.79284291400159 - 0.85373472095314 * r; }
vec2 fade(vec2 t) { return t*t*t*(t*(t*6.0-15.0)+10.0); }

float cnoise(vec2 P) {
  vec4 Pi = floor(P.xyxy) + vec4(0.0,0.0,1.0,1.0);
  vec4 Pf = fract(P.xyxy) - vec4(0.0,0.0,1.0,1.0);
  Pi = mod289(Pi);
  vec4 ix = Pi.xzxz;
  vec4 iy = Pi.yyww;
  vec4 fx = Pf.xzxz;
  vec4 fy = Pf.yyww;
  vec4 i = permute(permute(ix) + iy);
  vec4 gx = fract(i * (1.0/41.0)) * 2.0 - 1.0;
  vec4 gy = abs(gx) - 0.5;
  vec4 tx = floor(gx + 0.5);
  gx = gx - tx;
  vec2 g00 = vec2(gx.x, gy.x);
  vec2 g10 = vec2(gx.y, gy.y);
  vec2 g01 = vec2(gx.z, gy.z);
  vec2 g11 = vec2(gx.w, gy.w);
  vec4 norm = taylorInvSqrt(vec4(dot(g00,g00), dot(g01,g01), dot(g10,g10), dot(g11,g11)));
  g00 *= norm.x; g01 *= norm.y; g10 *= norm.z; g11 *= norm.w;
  float n00 = dot(g00, vec2(fx.x, fy.x));
  float n10 = dot(g10, vec2(fx.y, fy.y));
  float n01 = dot(g01, vec2(fx.z, fy.z));
  float n11 = dot(g11, vec2(fx.w, fy.w));
  vec2 fade_xy = fade(Pf.xy);
  vec2 n_x = mix(vec2(n00, n01), vec2(n10, n11), fade_xy.x);
  return 2.3 * mix(n_x.x, n_x.y, fade_xy.y);
}

const int OCTAVES = 8;
float fbm(vec2 p) {
  float value = 0.0;
  float amp = 1.0;
  float freq = waveFrequency;
  for (int i = 0; i < OCTAVES; i++) {
    value += amp * abs(cnoise(p));
    p *= freq;
    amp *= waveAmplitude;
  }
  return value;
}

float pattern(vec2 p) {
  vec2 p2 = p - time * waveSpeed;
  return fbm(p - fbm(p + fbm(p2)));
}

float getBayerValue(int x, int y) {
  if (y == 0) {
    if (x == 0) return 0.0/64.0;
    if (x == 1) return 48.0/64.0;
    if (x == 2) return 12.0/64.0;
    if (x == 3) return 60.0/64.0;
    if (x == 4) return 3.0/64.0;
    if (x == 5) return 51.0/64.0;
    if (x == 6) return 15.0/64.0;
    if (x == 7) return 63.0/64.0;
  } else if (y == 1) {
    if (x == 0) return 32.0/64.0;
    if (x == 1) return 16.0/64.0;
    if (x == 2) return 44.0/64.0;
    if (x == 3) return 28.0/64.0;
    if (x == 4) return 35.0/64.0;
    if (x == 5) return 19.0/64.0;
    if (x == 6) return 47.0/64.0;
    if (x == 7) return 31.0/64.0;
  } else if (y == 2) {
    if (x == 0) return 8.0/64.0;
    if (x == 1) return 56.0/64.0;
    if (x == 2) return 4.0/64.0;
    if (x == 3) return 52.0/64.0;
    if (x == 4) return 11.0/64.0;
    if (x == 5) return 59.0/64.0;
    if (x == 6) return 7.0/64.0;
    if (x == 7) return 55.0/64.0;
  } else if (y == 3) {
    if (x == 0) return 40.0/64.0;
    if (x == 1) return 24.0/64.0;
    if (x == 2) return 36.0/64.0;
    if (x == 3) return 20.0/64.0;
    if (x == 4) return 43.0/64.0;
    if (x == 5) return 27.0/64.0;
    if (x == 6) return 39.0/64.0;
    if (x == 7) return 23.0/64.0;
  } else if (y == 4) {
    if (x == 0) return 2.0/64.0;
    if (x == 1) return 50.0/64.0;
    if (x == 2) return 14.0/64.0;
    if (x == 3) return 62.0/64.0;
    if (x == 4) return 1.0/64.0;
    if (x == 5) return 49.0/64.0;
    if (x == 6) return 13.0/64.0;
    if (x == 7) return 61.0/64.0;
  } else if (y == 5) {
    if (x == 0) return 34.0/64.0;
    if (x == 1) return 18.0/64.0;
    if (x == 2) return 46.0/64.0;
    if (x == 3) return 30.0/64.0;
    if (x == 4) return 33.0/64.0;
    if (x == 5) return 17.0/64.0;
    if (x == 6) return 45.0/64.0;
    if (x == 7) return 29.0/64.0;
  } else if (y == 6) {
    if (x == 0) return 10.0/64.0;
    if (x == 1) return 58.0/64.0;
    if (x == 2) return 6.0/64.0;
    if (x == 3) return 54.0/64.0;
    if (x == 4) return 9.0/64.0;
    if (x == 5) return 57.0/64.0;
    if (x == 6) return 5.0/64.0;
    if (x == 7) return 53.0/64.0;
  } else if (y == 7) {
    if (x == 0) return 42.0/64.0;
    if (x == 1) return 26.0/64.0;
    if (x == 2) return 38.0/64.0;
    if (x == 3) return 22.0/64.0;
    if (x == 4) return 41.0/64.0;
    if (x == 5) return 25.0/64.0;
    if (x == 6) return 37.0/64.0;
    if (x == 7) return 21.0/64.0;
  }
  return 0.0;
}

vec3 dither(vec2 uv, vec3 color) {
  vec2 scaledCoord = floor(uv * resolution / pixelSize);
  int x = int(mod(scaledCoord.x, 8.0));
  int y = int(mod(scaledCoord.y, 8.0));
  float threshold = getBayerValue(x, y) - 0.25;
  float step = 1.0 / (colorNum - 1.0);
  color += threshold * step;
  float bias = 0.2;
  color = clamp(color - bias, 0.0, 1.0);
  return floor(color * (colorNum - 1.0) + 0.5) / (colorNum - 1.0);
}

void main() {
  vec2 uv = gl_FragCoord.xy / resolution.xy;
  vec2 centeredUv = uv - 0.5;
  centeredUv.x *= resolution.x / resolution.y;
  float f = pattern(centeredUv);
  if (enableMouseInteraction == 1) {
    vec2 mouseNDC = (mousePos / resolution - 0.5) * vec2(1.0, -1.0);
    mouseNDC.x *= resolution.x / resolution.y;
    float dist = length(centeredUv - mouseNDC);
    float effect = 1.0 - smoothstep(0.0, mouseRadius, dist);
    f -= 0.5 * effect;
  }
  vec3 col = mix(vec3(0.0), waveColor, f);
  col = dither(uv, col);
  gl_FragColor = vec4(col, 1.0);
}
`;

const gl = q({
  __name: "Dither",
  props: {
    waveSpeed: { default: 0.05 },
    waveFrequency: { default: 3 },
    waveAmplitude: { default: 0.3 },
    waveColor: { default: () => [0.5, 0.5, 0.5] },
    colorNum: { default: 4 },
    pixelSize: { default: 2 },
    disableAnimation: { type: Boolean, default: false },
    enableMouseInteraction: { type: Boolean, default: true },
    mouseRadius: { default: 1 },
  },
  setup(props) {
    const container = j(null);
    let context = null,
      canvas = null,
      program = null,
      shaders = [],
      buffers = [];
    let uniforms = {},
      frame = 0,
      poll = 0,
      observer = null,
      motion = null;
    let mounted = false,
      visible = true,
      generation = 0,
      ready = false;
    let targetMouse = [0, 0],
      currentMouse = [0, 0];
    function resize() {
      if (!canvas || !context || !container.value) return;

      canvas.width = Math.max(1, container.value.clientWidth);
      canvas.height = Math.max(1, container.value.clientHeight);
      context.viewport(0, 0, canvas.width, canvas.height);
      schedule();
    }
    function pointer(event) {
      const rect = container.value.getBoundingClientRect();
      targetMouse = [
        ((event.clientX - rect.left) / rect.width) * canvas.width,
        ((event.clientY - rect.top) / rect.height) * canvas.height,
      ];
    }
    function leave() {
      if (canvas) targetMouse = [canvas.width / 2, canvas.height / 2];
    }
    function draw(time) {
      frame = 0;
      if (!ready || !mounted || !visible || document.hidden || !context) return;
      const c = context,
        mouse = props.enableMouseInteraction && !motion.matches;
      if (mouse) {
        currentMouse[0] += 0.05 * (targetMouse[0] - currentMouse[0]);
        currentMouse[1] += 0.05 * (targetMouse[1] - currentMouse[1]);
      }
      c.useProgram(program);
      c.uniform1f(
        uniforms.time,
        props.disableAnimation || motion.matches ? 0 : time * 0.001,
      );
      c.uniform2f(uniforms.resolution, canvas.width, canvas.height);
      for (const name of [
        "waveSpeed",
        "waveFrequency",
        "waveAmplitude",
        "mouseRadius",
        "colorNum",
        "pixelSize",
      ])
        c.uniform1f(uniforms[name], props[name]);
      c.uniform3fv(uniforms.waveColor, props.waveColor);
      c.uniform2f(
        uniforms.mousePos,
        mouse ? currentMouse[0] : canvas.width / 2,
        mouse ? currentMouse[1] : canvas.height / 2,
      );
      c.uniform1i(uniforms.enableMouseInteraction, mouse ? 1 : 0);
      c.clear(c.COLOR_BUFFER_BIT);
      c.drawArrays(c.TRIANGLES, 0, 3);
      if (!motion.matches && !props.disableAnimation)
        frame = requestAnimationFrame(draw);
    }
    function schedule() {
      cancelAnimationFrame(frame);
      frame = 0;
      if (mounted && ready && visible && !document.hidden)
        frame = requestAnimationFrame(draw);
    }
    function cleanup() {
      generation++;
      ready = false;
      cancelAnimationFrame(frame);
      clearTimeout(poll);
      frame = 0;
      poll = 0;
      canvas?.removeEventListener("webglcontextlost", lost);
      if (context) {
        for (const buffer of buffers) context.deleteBuffer(buffer);
        for (const shader of shaders) context.deleteShader(shader);
        if (program) context.deleteProgram(program);
        context.getExtension("WEBGL_lose_context")?.loseContext();
      }
      canvas?.remove();
      canvas = null;
      context = null;
      program = null;
      shaders = [];
      buffers = [];
      uniforms = {};
    }
    function lost() {
      cleanup();
    }
    function initialize() {
      cleanup();
      const ticket = generation;
      if (!mounted || !container.value) return;
      canvas = document.createElement("canvas");
      context = canvas.getContext("webgl", {
        alpha: true,
        antialias: false,
        depth: false,
        stencil: false,
      });
      if (!context) {
        cleanup();
        return;
      }
      const c = context;
      canvas.style.cssText = "width:100%;height:100%;display:block";
      canvas.addEventListener("webglcontextlost", lost);
      const parallel = c.getExtension("KHR_parallel_shader_compile");
      for (const [type, source] of [
        [c.VERTEX_SHADER, fl],
        [c.FRAGMENT_SHADER, bl],
      ]) {
        const shader = c.createShader(type);
        c.shaderSource(shader, source);
        c.compileShader(shader);
        shaders.push(shader);
      }
      program = c.createProgram();
      for (const shader of shaders) c.attachShader(program, shader);
      c.linkProgram(program);
      const started = performance.now();
      function finish() {
        poll = 0;
        if (!mounted || ticket !== generation || c.isContextLost()) return;
        if (
          parallel &&
          !c.getProgramParameter(program, parallel.COMPLETION_STATUS_KHR)
        ) {
          if (performance.now() - started > 15000) {
            cleanup();
            return;
          }
          poll = window.setTimeout(finish, 16);
          return;
        }
        if (!c.getProgramParameter(program, c.LINK_STATUS)) {
          cleanup();
          return;
        }
        c.useProgram(program);
        for (const [name, data] of [
          ["position", [-1, -1, 3, -1, -1, 3]],
          ["uv", [0, 0, 2, 0, 0, 2]],
        ]) {
          const location = c.getAttribLocation(program, name);
          if (location < 0) continue;
          const buffer = c.createBuffer();
          buffers.push(buffer);
          c.bindBuffer(c.ARRAY_BUFFER, buffer);
          c.bufferData(c.ARRAY_BUFFER, new Float32Array(data), c.STATIC_DRAW);
          c.enableVertexAttribArray(location);
          c.vertexAttribPointer(location, 2, c.FLOAT, false, 0, 0);
        }
        for (const name of [
          "time",
          "resolution",
          "waveSpeed",
          "waveFrequency",
          "waveAmplitude",
          "waveColor",
          "mousePos",
          "enableMouseInteraction",
          "mouseRadius",
          "colorNum",
          "pixelSize",
        ])
          uniforms[name] = c.getUniformLocation(program, name);
        c.clearColor(0, 0, 0, 0);
        c.enable(c.BLEND);
        c.blendFunc(c.SRC_ALPHA, c.ONE_MINUS_SRC_ALPHA);
        container.value.appendChild(canvas);
        ready = true;
        resize();
      }
      finish();
    }
    ie(() => {
      mounted = true;
      motion = window.matchMedia("(prefers-reduced-motion: reduce)");
      motion.addEventListener("change", schedule);
      document.addEventListener("visibilitychange", schedule);
      window.addEventListener("resize", resize);
      container.value.addEventListener("mousemove", pointer);
      container.value.addEventListener("mouseleave", leave);
      observer = new IntersectionObserver(([entry]) => {
        visible = entry.isIntersecting;
        schedule();
      });
      observer.observe(container.value);
      initialize();
    });
    de(() => {
      mounted = false;
      observer?.disconnect();
      motion?.removeEventListener("change", schedule);
      document.removeEventListener("visibilitychange", schedule);
      window.removeEventListener("resize", resize);
      container.value?.removeEventListener("mousemove", pointer);
      container.value?.removeEventListener("mouseleave", leave);
      cleanup();
    });
    le(
      () => ({ ...props }),
      () => schedule(),
      { deep: true },
    );
    return () => (
      r(),
      d("div", { ref: container, class: "dither-canvas" }, null, 512)
    );
  },
});
const nt = R(gl, [["__scopeId", "data-v-4c4f25dd"]]);
export { nt, nt as default };
