/**
 * Strips ANSI/VT escape sequences (CSI, OSC, 2-byte ESC) and processes
 * carriage returns / backspaces into readable plain text for audit logs.
 */
export function stripAnsiTranscript(raw: string): string {
  if (!raw) return '';

  // Remove OSC sequences: ESC ] ... BEL or ST
  let text = raw.replace(/\x1b\][^\x07\x1b]*(?:\x07|\x1b\\)/g, '');
  // Remove CSI sequences: ESC [ ... final byte (@-~)
  text = text.replace(/\x1b\[[0-9;?]*[ -/]*[@-~]/g, '');
  // Remove remaining single/2-byte ESC sequences
  text = text.replace(/\x1b[@-Z\\-_]|\x1b./g, '');
  // Normalize CRLF -> LF, strip standalone CR (overwrite-style prompts like --More--)
  text = text.replace(/\r\n/g, '\n');

  const out: string[] = [];
  for (let i = 0; i < text.length; i++) {
    const ch = text[i];
    if (ch === '\b' || ch === '\x7f') {
      if (out.length > 0 && out[out.length - 1] !== '\n') {
        out.pop();
      }
      continue;
    }
    if (ch === '\r') {
      // Rewind to start of current line
      while (out.length > 0 && out[out.length - 1] !== '\n') {
        out.pop();
      }
      continue;
    }
    const code = ch.charCodeAt(0);
    if (code === 9 || code === 10 || code >= 32) {
      out.push(ch);
    }
  }
  return out.join('');
}
