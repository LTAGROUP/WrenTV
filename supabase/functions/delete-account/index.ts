// delete-account: a signed-in user deletes their own Wren TV account.
//
// POST { "password": "…" } with the user's access token → { ok: true }
//
// The password is checked here, not only in the app: media servers may have
// been given an access token by older apps, and a token alone must not be
// enough to delete an account.
//
// Deleting the user removes their profile, servers, shares, sent invites and
// TV sign-in codes with it (every table references auth.users with "on delete
// cascade"). Invites sent to them are only tied to their email address, so
// those are deleted here.
import { createClient } from "npm:@supabase/supabase-js@2";

const cors = {
  "Access-Control-Allow-Origin": "*",
  "Access-Control-Allow-Headers": "authorization, x-client-info, apikey, content-type",
  "Access-Control-Allow-Methods": "POST, OPTIONS",
};

function json(body: unknown, status = 200) {
  return new Response(JSON.stringify(body), { status, headers: { ...cors, "Content-Type": "application/json" } });
}

Deno.serve(async (req) => {
  if (req.method === "OPTIONS") return new Response("ok", { headers: cors });
  if (req.method !== "POST") return json({ error: "method not allowed" }, 405);

  const url = Deno.env.get("SUPABASE_URL")!;
  const anon = Deno.env.get("SUPABASE_ANON_KEY")!;
  const service = Deno.env.get("SUPABASE_SERVICE_ROLE_KEY")!;
  const auth = { persistSession: false, autoRefreshToken: false };

  const userClient = createClient(url, anon, {
    auth,
    global: { headers: { Authorization: req.headers.get("Authorization") ?? "" } },
  });
  const { data: { user }, error: userErr } = await userClient.auth.getUser();
  if (userErr || !user?.email) return json({ error: "Sign in to delete your account." }, 401);

  let password = "";
  try {
    const body = await req.json();
    if (typeof body.password === "string") password = body.password;
  } catch {
    return json({ error: "invalid body" }, 400);
  }
  if (!password) return json({ error: "Enter your password." }, 400);

  const { data: check, error: checkErr } = await createClient(url, anon, { auth })
    .auth.signInWithPassword({ email: user.email, password });
  if (checkErr || check.user?.id !== user.id) {
    if (checkErr?.status === 429) return json({ error: "Too many tries. Wait a few minutes and try again." }, 429);
    if (checkErr && (checkErr.status ?? 500) >= 500) return json({ error: "Couldn't check your password. Try again." }, 502);
    return json({ error: "That password isn't right." }, 403);
  }

  const admin = createClient(url, service, { auth });
  const { error: inviteErr } = await admin.from("share_invites").delete().eq("email", user.email.toLowerCase());
  if (inviteErr) {
    console.error("invites:", inviteErr.message);
    return json({ error: "Couldn't delete your account. Try again." }, 500);
  }
  const { error: delErr } = await admin.auth.admin.deleteUser(user.id);
  if (delErr) {
    console.error("delete user:", delErr.message);
    return json({ error: "Couldn't delete your account. Try again." }, 500);
  }
  return json({ ok: true });
});
