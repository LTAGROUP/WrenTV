-- 1. Invites wait for an answer. They used to turn into access by themselves
--    the next time the invited person signed in, so anyone who knew an email
--    address could put their server in that person's account.
-- 2. TV sign-in codes are limited per caller. One limit was shared by
--    everyone, so one caller could use up every code and keep all TVs from
--    signing in.

-- ----------------------------------------------------------------- invites

-- Apps from before this change call this at every sign-in. It stays so they
-- keep working, but accepts nothing.
create or replace function public.accept_invites()
returns integer
language sql
stable
security definer
set search_path = ''
as $$ select 0; $$;
revoke execute on function public.accept_invites() from public, anon;
grant execute on function public.accept_invites() to authenticated;

-- The invites waiting for the caller. The sender's address comes from their
-- sign-in (auth.users), not from the profile they can edit themselves.
create function public.my_invites()
returns table (id uuid, server_name text, from_name text, from_email text, created_at timestamptz)
language sql
stable
security definer
set search_path = ''
as $$
  select i.id, left(s.name, 80), left(coalesce(p.display_name, ''), 80), coalesce(u.email, '')::text, i.created_at
  from public.share_invites i
  join public.servers s on s.id = i.server_id
  join auth.users u on u.id = s.owner_id
  left join public.profiles p on p.id = s.owner_id
  where i.email = lower((select auth.jwt() ->> 'email')) and s.owner_id <> (select auth.uid())
  order by i.created_at desc
  limit 50;
$$;
revoke execute on function public.my_invites() from public, anon;
grant execute on function public.my_invites() to authenticated;

-- Accepts or declines one invite sent to the caller. Either way it's gone
-- afterwards. False when there is no such invite (cancelled, or answered on
-- another device).
create function public.answer_invite(p_invite_id uuid, p_accept boolean)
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

-- Owners could also add a share row themselves, skipping the invite. They
-- can still see shares, change which libraries one covers, and remove it.
drop policy "shares: owner manages" on public.server_shares;
create policy "shares: owner can change" on public.server_shares
  for update to authenticated
  using ((select private.owns_server(server_id)))
  with check ((select private.owns_server(server_id)));
create policy "shares: owner can remove" on public.server_shares
  for delete to authenticated
  using ((select private.owns_server(server_id)));
revoke insert, update on public.server_shares from anon, authenticated;
grant update (library_ids) on public.server_shares to authenticated;

-- ---------------------------------------------------------- TV sign-in codes

alter table private.device_links add column caller text not null default '';
create index device_links_caller_idx on private.device_links (caller);
create index device_links_expires_idx on private.device_links (expires_at);

-- Who is calling: the address the API gateway saw, or '' when unknown. An
-- IPv6 home has a whole /64 to pick from, so that counts as one caller.
create function private.caller_network()
returns text
language plpgsql
stable
security definer
set search_path = ''
as $$
declare
  v_headers json := nullif(current_setting('request.headers', true), '')::json;
  v_addr inet;
begin
  -- Cloudflare, in front of the API, sets the first and drops what the
  -- caller sent; X-Forwarded-For is only for when it's missing.
  v_addr := trim(coalesce(nullif(v_headers ->> 'cf-connecting-ip', ''),
                          split_part(v_headers ->> 'x-forwarded-for', ',', 1)))::inet;
  if family(v_addr) = 6 then
    return network(set_masklen(v_addr, 64))::text;
  end if;
  return coalesce(host(v_addr), '');
exception when others then
  return '';
end;
$$;
revoke execute on function private.caller_network() from public, anon, authenticated;

create or replace function public.create_device_link(p_device_name text, p_platform text)
returns table (code text, device_secret text, expires_at timestamptz)
language plpgsql
volatile
security definer
set search_path = ''
as $$
declare
  v_code text;
  v_secret text := encode(extensions.gen_random_bytes(24), 'hex');
  v_alphabet text := 'ABCDEFGHJKLMNPQRSTUVWXYZ23456789';
  v_expires timestamptz := now() + interval '10 minutes';
  v_caller text := private.caller_network();
  i integer;
begin
  delete from private.device_links where device_links.expires_at < now();
  if v_caller <> '' then
    -- One at a time per caller, so requests sent together can't slip past.
    perform pg_advisory_xact_lock(hashtextextended('device_link:' || v_caller, 0));
    if (select count(*) from private.device_links d where d.caller = v_caller) >= 20 then
      raise exception 'too many sign-in codes waiting; try again in a few minutes';
    end if;
  end if;
  -- Only a backstop for the table's size now.
  if (select count(*) from private.device_links) >= 20000 then
    raise exception 'too many sign-in codes waiting; try again in a few minutes';
  end if;
  loop
    v_code := '';
    for i in 1..8 loop
      v_code := v_code || substr(v_alphabet, 1 + (get_byte(extensions.gen_random_bytes(1), 0) % 32), 1);
    end loop;
    exit when not exists (select 1 from private.device_links d where d.code = v_code);
  end loop;
  insert into private.device_links (code, device_secret_hash, device_name, platform, expires_at, caller)
  values (v_code, encode(extensions.digest(v_secret, 'sha256'), 'hex'), left(coalesce(p_device_name, ''), 100),
          left(coalesce(p_platform, ''), 40), v_expires, v_caller);
  return query select v_code, v_secret, v_expires;
end;
$$;
revoke execute on function public.create_device_link(text, text) from public;
grant execute on function public.create_device_link(text, text) to anon, authenticated;
