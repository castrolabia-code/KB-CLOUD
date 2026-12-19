// What the panel can show by itself, mirroring the server's /files/view allow-list (ADR-0025).
export type ViewKind = "pdf" | "image" | "text" | "audio";

const kinds: Record<string, ViewKind> = {
  pdf: "pdf",
  jpg: "image", jpeg: "image", png: "image", gif: "image", webp: "image",
  txt: "text", md: "text", csv: "text", log: "text", json: "text", xml: "text", ini: "text", yaml: "text", yml: "text",
  mp3: "audio", m4a: "audio", aac: "audio", ogg: "audio", oga: "audio", opus: "audio", flac: "audio", wav: "audio",
};

export function viewKind(name: string): ViewKind | null {
  const i = name.lastIndexOf(".");
  return i < 0 ? null : kinds[name.slice(i + 1).toLowerCase()] ?? null;
}

/** Text larger than this is downloaded rather than shown. */
export const MAX_TEXT = 2 * 1024 * 1024;

const COVER = /^(cover|folder|front|albumart)\.(jpe?g|png|webp)$/i;
/** A folder picture commonly used as the album cover. */
export const isCover = (name: string) => COVER.test(name);
