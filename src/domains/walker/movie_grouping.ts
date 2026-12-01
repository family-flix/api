import type { SearchedMovie } from "./index";

/** Only movies already classified in one directory may supply grouping evidence. */
export function numbered_movie_episodes(movies: SearchedMovie[]): Map<string, string> {
  const episodes = new Map<string, string>();
  for (const movie of movies) {
    // 数字前缀也可能属于 AV 番号，不能拿它当作集号。
    if (/^[0-9]{3,6}[a-z]{2,10}\s*[-‐‑‒–—−]\s*[0-9]{2,8}\b/i.test(movie.file_name)) continue;
    const matched = movie.file_name.match(/^([0-9]+)\s*(?=[a-zA-Z\p{Script=Han}])/u);
    if (!matched || matched[1] === movie.year) continue;
    const number = Number(matched[1]);
    if (!Number.isSafeInteger(number)) continue;
    episodes.set(movie.file_id, `E${String(number).padStart(2, "0")}`);
  }
  return new Set(episodes.values()).size > 1 ? episodes : new Map();
}
