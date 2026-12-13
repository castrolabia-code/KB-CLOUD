// Vite empties the output directory; restore the tracked placeholder so the
// Go embed pattern (internal/webui/dist) always matches and git stays clean.
import { writeFileSync } from "node:fs";
writeFileSync(new URL("../../server/internal/webui/dist/.gitkeep", import.meta.url), "");
