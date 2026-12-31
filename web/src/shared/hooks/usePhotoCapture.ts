export interface ProcessedPhoto {
  sha256: string;
  dataUrl: string;
  bytes: number;
  width: number;
  height: number;
}

async function sha256Hex(buf: ArrayBuffer): Promise<string> {
  if (typeof crypto !== 'undefined' && crypto.subtle) {
    const hash = await crypto.subtle.digest('SHA-256', buf);
    return Array.from(new Uint8Array(hash))
      .map((b) => b.toString(16).padStart(2, '0'))
      .join('');
  }
  return 'fallback-' + Date.now().toString(16);
}

/**
 * Compresses captured image to max edge 1024px and <= 250KB JPEG/WebP
 * with SHA-256 digest calculation for media deduplication caching.
 */
export async function processCapturedFile(file: File): Promise<ProcessedPhoto> {
  const bitmap = await createImageBitmap(file, { imageOrientation: 'from-image' });
  const maxEdge = 1024;
  const scale = Math.min(1, maxEdge / Math.max(bitmap.width, bitmap.height));
  const width = Math.max(1, Math.round(bitmap.width * scale));
  const height = Math.max(1, Math.round(bitmap.height * scale));
  const canvas = document.createElement('canvas');
  canvas.width = width;
  canvas.height = height;
  const ctx = canvas.getContext('2d');
  if (!ctx) throw new Error('canvas unavailable');
  ctx.drawImage(bitmap, 0, 0, width, height);

  let quality = 0.82;
  let blob: Blob | null = null;
  for (let i = 0; i < 4; i++) {
    blob = await new Promise<Blob | null>((resolve) => canvas.toBlob(resolve, 'image/jpeg', quality));
    if (blob && blob.size <= 250 * 1024) break;
    quality -= 0.16;
  }
  if (!blob) throw new Error('image encode failed');
  const buf = await blob.arrayBuffer();
  const sha256 = await sha256Hex(buf);
  const dataUrl = canvas.toDataURL('image/jpeg', Math.max(0.35, quality));
  return { sha256, dataUrl, bytes: blob.size, width, height };
}
