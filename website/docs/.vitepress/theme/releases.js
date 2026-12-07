export function classifyAsset(name) {
  const n = String(name).toLowerCase();
  if (!/\.(exe|msi|zip|dmg|pkg|appimage|deb|rpm|tar\.gz)$/.test(n)) return null;
  const platform = /\.exe$|\.msi$|windows|win64|win32|[-_.]win[-_.]/.test(n)
    ? "windows"
    : /\.dmg$|\.pkg$|macos|darwin|osx/.test(n)
      ? "macos"
      : /\.appimage$|\.deb$|\.rpm$|linux/.test(n)
        ? "linux"
        : null;
  if (!platform) return null;
  const arch = /arm64|aarch64/.test(n)
    ? "ARM64"
    : /x86_64|amd64|x64|win64/.test(n)
      ? "x64"
      : /universal/.test(n)
        ? "Universal"
        : /i[3-6]86|x86|win32/.test(n)
          ? "x86"
          : "—";
  const portable =
    /portable|绿色/.test(n) || (platform === "windows" && /\.zip$/.test(n));
  const kind = portable
    ? "portable"
    : /\.(dmg|pkg|exe|msi|deb|rpm)$/.test(n)
      ? "installer"
      : "archive";
  return { platform, arch, portable, kind };
}
export function validRepository(repo) {
  return (
    typeof repo === "string" &&
    /^[A-Za-z0-9_.-]+\/[A-Za-z0-9_.-]+$/.test(repo) &&
    !repo.split("/").some((v) => v === "." || v === "..")
  );
}
function trustedUrl(value, repo, asset = false) {
  try {
    const u = new URL(value);
    if (
      u.protocol !== "https:" ||
      u.hostname !== "github.com" ||
      u.username ||
      u.password ||
      u.port
    )
      return "";
    if (
      repo &&
      !u.pathname
        .toLowerCase()
        .startsWith(
          `/${repo}/releases/${asset ? "download/" : "tag/"}`.toLowerCase(),
        )
    )
      return "";
    return u.href;
  } catch {
    return "";
  }
}
export function normalizeRelease(raw, repo) {
  if (!raw || typeof raw.tag_name !== "string" || !Array.isArray(raw.assets))
    throw new Error("Invalid release response");
  const assets = [],
    checksums = [];
  for (const a of raw.assets) {
    if (typeof a?.name !== "string") continue;
    const url = trustedUrl(a.browser_download_url, repo, true);
    if (!url) continue;
    if (
      /^(SHA256SUMS|SHA512SUMS)(\.sig)?$|\.(sha256|sha512|sig|asc)$/i.test(
        a.name,
      )
    ) {
      checksums.push({ name: a.name, url });
      continue;
    }
    const type = classifyAsset(a.name);
    if (type)
      assets.push({
        ...type,
        name: a.name,
        url,
        size: Math.max(0, Number(a.size) || 0),
        digest:
          typeof a.digest === "string" &&
          /^sha256:[a-f0-9]{64}$/i.test(a.digest)
            ? a.digest
            : "",
      });
  }
  return {
    version: raw.tag_name,
    date: typeof raw.published_at === "string" ? raw.published_at : "",
    notes: typeof raw.body === "string" ? raw.body : "",
    url: trustedUrl(raw.html_url, repo),
    prerelease: raw.prerelease === true,
    assets,
    checksums,
  };
}
export class ReleaseError extends Error {
  constructor(status, reset = "") {
    super(`GitHub HTTP ${status}`);
    this.status = status;
    this.reset = reset;
  }
}
export async function fetchReleases(repo, signal, page = 1, perPage = 10) {
  if (!validRepository(repo)) throw new Error("Invalid repository");
  if (
    !Number.isInteger(page) ||
    page < 1 ||
    !Number.isInteger(perPage) ||
    perPage < 1 ||
    perPage > 100
  )
    throw new Error("Invalid pagination");
  const response = await fetch(
    `https://api.github.com/repos/${repo}/releases?per_page=${perPage}&page=${page}`,
    { signal, headers: { Accept: "application/vnd.github+json" } },
  );
  if (!response.ok)
    throw new ReleaseError(
      response.status,
      response.headers.get("x-ratelimit-reset") || "",
    );
  const raw = await response.json();
  if (!Array.isArray(raw)) throw new Error("Invalid releases response");
  return {
    releases: raw.filter((r) => !r.draft).map((r) => normalizeRelease(r, repo)),
    hasMore: !!response.headers.get("link")?.includes('rel="next"'),
  };
}
export async function fetchRelease(repo, signal) {
  if (!validRepository(repo)) throw new Error("Invalid repository");
  const response = await fetch(
    `https://api.github.com/repos/${repo}/releases/latest`,
    { signal, headers: { Accept: "application/vnd.github+json" } },
  );
  if (!response.ok) throw new ReleaseError(response.status);
  return normalizeRelease(await response.json(), repo);
}
export function formatSize(bytes) {
  return bytes >= 1048576
    ? `${(bytes / 1048576).toFixed(1)} MB`
    : `${Math.ceil(bytes / 1024)} KB`;
}
