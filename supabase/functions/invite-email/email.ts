// The invite email. It looks like the account emails in supabase/email/apply.py.

const WATCH_URL = "https://watch.wrentv.com";
const EMBER = "#E04A2A", INK = "#1C1A21", CREAM = "#F7F1E8", MUTED = "#6b645e", LINE = "#e7dfd3";

export interface Invite {
  email: string;
  server_name: string;
  from_name: string;
  from_email: string;
  has_account: boolean;
}

function esc(s: string) {
  return s.replace(/[&<>"']/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" })[c]!);
}

// Names are whatever the sender typed. One that looks like a web or email
// address is left out: mail apps would turn it into a link in our email.
export function safeName(s: string) {
  const name = s.replace(/[\p{C}\p{Z}\s]+/gu, " ").trim();
  return /:\/\/|@|[\p{L}\p{N}-]\.\p{L}{2,}/u.test(name) ? "" : name;
}

export function inviteEmail(i: Invite) {
  const server = safeName(i.server_name);
  const name = safeName(i.from_name);
  // After the #, so the address never reaches a web server or its logs.
  const link = `${WATCH_URL}/invite#${new URLSearchParams({ email: i.email, ...(i.has_account ? {} : { new: "1" }) })}`;
  const action = i.has_account ? "Sign in to accept" : "Create your account";
  const next = i.has_account
    ? "Sign in with this email address, then accept the invite to add the server to your account."
    : "Create a free Wren TV account with this email address, then accept the invite to start watching.";
  const what = server || "a Wren TV server";
  const who = name ? `${name} (${i.from_email})` : i.from_email;
  const whoHtml = name ? `<b>${esc(name)}</b> (${esc(i.from_email)})` : `<b>${esc(i.from_email)}</b>`;
  const footer = `This was sent to ${i.email}. If you don't know the sender, ignore this email: nothing is shared unless you accept.`;

  const html = `<!doctype html>
<html lang="en">
<head><meta charset="utf-8"><meta name="viewport" content="width=device-width,initial-scale=1"><meta name="color-scheme" content="light"><title>You're invited</title></head>
<body style="margin:0;padding:0;background:${CREAM}">
  <table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="background:${CREAM}">
    <tr><td align="center" style="padding:32px 16px">
      <table role="presentation" width="100%" cellpadding="0" cellspacing="0" style="max-width:520px;background:#ffffff;border:1px solid ${LINE};border-radius:14px;font-family:-apple-system,BlinkMacSystemFont,'Segoe UI',Roboto,Helvetica,Arial,sans-serif;color:${INK}">
        <tr><td style="padding:28px 32px 8px">
          <img src="https://wrentv.com/icon-192.png" width="40" height="40" alt="Wren TV" style="display:block;border-radius:9px">
        </td></tr>
        <tr><td style="padding:12px 32px 4px;font-size:22px;font-weight:700">You're invited to ${esc(what)}</td></tr>
        <tr><td style="padding:4px 32px 16px;font-size:15px;line-height:1.5">${whoHtml} wants to share ${server ? `<b>${esc(server)}</b>` : "their server"} with you on Wren TV. ${next}</td></tr>
        <tr><td style="padding:8px 32px 24px">
          <a href="${esc(link)}" style="display:inline-block;background:${EMBER};color:#ffffff;font-weight:700;font-size:15px;text-decoration:none;padding:12px 22px;border-radius:8px">${action}</a>
        </td></tr>
        <tr><td style="padding:20px 32px 28px;color:${MUTED};font-size:13px;line-height:1.5;border-top:1px solid ${LINE}">
          ${esc(footer)}<br>Wren TV &middot; <a href="https://wrentv.com" style="color:${MUTED}">wrentv.com</a>
        </td></tr>
      </table>
    </td></tr>
  </table>
</body>
</html>
`;
  const text = `${who} wants to share ${server || "their server"} with you on Wren TV.\n\n${next}\n\n${action}: ${link}\n\n${footer}\n`;
  return { subject: `${name || i.from_email} invited you to ${what}`, html, text };
}
