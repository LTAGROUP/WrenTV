// invite-email: tells someone a server was shared with them.
//
// POST { "inviteId": "<share_invites.id>" } with the server owner's access token
//   → { ok: true } once the mail service has taken the email.
//
// The email only points at the web player's sign-in page. It carries no token,
// so forwarding it gives nobody access.
//
// Secrets: BREVO_API_KEY (Brevo > SMTP & API > API keys; not the SMTP password)
// and INVITE_FROM_EMAIL, a sender verified in Brevo.
import { createClient } from "npm:@supabase/supabase-js@2";
import { inviteEmail } from "./email.ts";

const cors = {
  "Access-Control-Allow-Origin": "*",
  "Access-Control-Allow-Headers": "authorization, x-client-info, apikey, content-type",
  "Access-Control-Allow-Methods": "POST, OPTIONS",
};

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { ...cors, "Content-Type": "application/json" } });
}

const REFUSED: Record<string, [string, number]> = {
  not_found: ["That invite no longer exists.", 404],
  wait: ["An email was just sent. Wait a minute before sending another.", 429],
  limit: ["Too many invite emails today. Try again tomorrow.", 429],
};

Deno.serve(async (req) => {
  if (req.method === "OPTIONS") return new Response("ok", { headers: cors });
  if (req.method !== "POST") return json({ error: "method not allowed" }, 405);

  const url = Deno.env.get("SUPABASE_URL")!;
  const authHeader = req.headers.get("Authorization") ?? "";
  const userClient = createClient(url, Deno.env.get("SUPABASE_ANON_KEY")!, { global: { headers: { Authorization: authHeader } } });
  const { data: { user }, error: userErr } = await userClient.auth.getUser();
  if (userErr || !user) return json({ error: "Sign in to share a server." }, 401);

  let inviteId = "";
  try {
    inviteId = String((await req.json()).inviteId ?? "");
  } catch {
    return json({ error: "invalid body" }, 400);
  }
  if (!/^[0-9a-f-]{36}$/i.test(inviteId)) return json({ error: "invalid invite" }, 400);

  const apiKey = Deno.env.get("BREVO_API_KEY");
  const from = Deno.env.get("INVITE_FROM_EMAIL");
  if (!apiKey || !from) {
    console.error("BREVO_API_KEY or INVITE_FROM_EMAIL is not set");
    return json({ error: "Invite emails aren't set up." }, 503);
  }

  const admin = createClient(url, Deno.env.get("SUPABASE_SERVICE_ROLE_KEY")!);
  const { data, error } = await admin.rpc("begin_invite_email", { p_invite_id: inviteId, p_user_id: user.id });
  const invite = Array.isArray(data) ? data[0] : null;
  if (error || !invite) {
    console.error("begin_invite_email", error?.message);
    return json({ error: "Couldn't send the email." }, 500);
  }
  if (invite.status !== "ok") {
    const [message, status] = REFUSED[invite.status] ?? ["Couldn't send the email.", 500];
    return json({ error: message }, status);
  }

  const { subject, html, text } = inviteEmail(invite);
  let failure = "";
  try {
    const res = await fetch(Deno.env.get("BREVO_API_URL") ?? "https://api.brevo.com/v3/smtp/email", {
      method: "POST",
      headers: { "api-key": apiKey, "Content-Type": "application/json", Accept: "application/json" },
      body: JSON.stringify({
        sender: { name: "Wren TV", email: from },
        to: [{ email: invite.email }],
        subject,
        htmlContent: html,
        textContent: text,
      }),
      signal: AbortSignal.timeout(15000),
    });
    if (!res.ok) failure = `${res.status} ${(await res.text()).slice(0, 300)}`;
    else await res.body?.cancel();
  } catch (e) {
    failure = String(e);
  }
  if (failure) {
    console.error("Brevo:", failure);
    await admin.rpc("cancel_invite_email", { p_send_id: invite.send_id });
    return json({ error: "Couldn't send the email." }, 502);
  }
  return json({ ok: true });
});
