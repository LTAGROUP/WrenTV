-- One server per account: the one it runs, or one shared with it.
--
-- Profiles, watch history and Simkl links live on each server and don't
-- follow anyone to another, so an account belongs to one. Nothing new is
-- stored here. Accounts that already have more than one keep them; they just
-- can't add another. To move, an account first leaves or removes the one it
-- has.

-- Refuses if the account has a server other than this one. One at a time per
-- account, so two requests sent together can't both pass.
create function private.require_no_other_server(p_user_id uuid, p_server_id uuid)
returns void
language plpgsql
volatile
security definer
set search_path = ''
as $$
begin
  perform pg_advisory_xact_lock(hashtextextended('one_server:' || p_user_id::text, 0));
  if exists (select 1 from public.servers s where s.owner_id = p_user_id and s.id is distinct from p_server_id) then
    raise exception 'This account already has a server. Remove it from the account first, or use another account.';
  end if;
  if exists (select 1 from public.server_shares sh where sh.user_id = p_user_id and sh.server_id is distinct from p_server_id) then
    raise exception 'This account already uses a server someone shared with it. Leave that one first, or use another account.';
  end if;
end;
$$;
revoke execute on function private.require_no_other_server(uuid, uuid) from public, anon, authenticated;

-- As before, plus the check when the server is new to the account. Claiming
-- your own server again (to renew its secret) is always allowed.
create or replace function public.claim_server(p_machine_id text, p_name text, p_secret text)
returns uuid
language plpgsql
security definer
set search_path = ''
as $$
declare
  v_uid uuid := (select auth.uid());
  v_server public.servers;
begin
  if v_uid is null then
    raise exception 'not signed in';
  end if;
  if length(p_secret) < 32 then
    raise exception 'secret too short';
  end if;
  select * into v_server from public.servers where machine_id = p_machine_id;
  if found then
    if v_server.owner_id <> v_uid then
      raise exception 'server is already claimed by another account';
    end if;
    update public.servers set name = p_name where id = v_server.id;
  else
    perform private.require_no_other_server(v_uid, null);
    insert into public.servers (owner_id, machine_id, name)
    values (v_uid, p_machine_id, p_name)
    returning * into v_server;
  end if;
  insert into private.server_secrets (server_id, secret_hash)
  values (v_server.id, encode(extensions.digest(p_secret, 'sha256'), 'hex'))
  on conflict (server_id) do update set secret_hash = excluded.secret_hash;
  return v_server.id;
end;
$$;
revoke execute on function public.claim_server(text, text, text) from public, anon;
grant execute on function public.claim_server(text, text, text) to authenticated;

-- As before, plus the check when accepting. A refused accept leaves the
-- invite waiting, so it can be accepted after leaving the other server.
create or replace function public.answer_invite(p_invite_id uuid, p_accept boolean)
returns boolean
language plpgsql
volatile
security definer
set search_path = ''
as $$
declare
  v_uid uuid := (select auth.uid());
  v_invite public.share_invites;
begin
  if v_uid is null then
    raise exception 'not signed in';
  end if;
  delete from public.share_invites i
  where i.id = p_invite_id and i.email = lower((select auth.jwt() ->> 'email'))
  returning * into v_invite;
  if not found then
    return false;
  end if;
  if p_accept then
    -- An invite to a server already shared with them only changes libraries.
    if not exists (select 1 from public.server_shares sh where sh.server_id = v_invite.server_id and sh.user_id = v_uid) then
      perform private.require_no_other_server(v_uid, v_invite.server_id);
    end if;
    insert into public.server_shares (server_id, user_id, library_ids)
    select v_invite.server_id, v_uid, v_invite.library_ids
    from public.servers s where s.id = v_invite.server_id and s.owner_id <> v_uid
    on conflict (server_id, user_id) do update set library_ids = excluded.library_ids;
  end if;
  return true;
end;
$$;
revoke execute on function public.answer_invite(uuid, boolean) from public, anon;
grant execute on function public.answer_invite(uuid, boolean) to authenticated;
