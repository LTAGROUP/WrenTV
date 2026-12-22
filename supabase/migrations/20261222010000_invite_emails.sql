-- Sharing a server emails the person it's shared with. The invite-email edge
-- function sends it; these decide whether it may, so the limits can't be
-- skipped by calling the function directly.

-- One row per email sent. It outlives the invite: cancelling and inviting
-- again must not reset the limits.
create table private.invite_emails (
  id uuid primary key default gen_random_uuid(),
  owner_id uuid not null references auth.users (id) on delete cascade,
  email text not null,
  sent_at timestamptz not null default now()
);
create index invite_emails_sent_at_idx on private.invite_emails (sent_at);
create index invite_emails_owner_id_idx on private.invite_emails (owner_id);

-- Checks that p_user_id owns the invite's server and is within the limits,
-- records the email, and returns what it should say. status is 'ok',
-- 'not_found', 'wait' (sent moments ago) or 'limit'. has_account is only for
-- the email itself: the person sharing must not learn it.
create function public.begin_invite_email(p_invite_id uuid, p_user_id uuid)
returns table (status text, send_id uuid, email text, server_name text, from_name text, from_email text, has_account boolean)
language plpgsql
volatile
security definer
set search_path = ''
as $$
declare
  v_email text;
  v_server text;
  v_send uuid;
begin
  select i.email, s.name into v_email, v_server
  from public.share_invites i
  join public.servers s on s.id = i.server_id
  where i.id = p_invite_id and s.owner_id = p_user_id;
  if not found then
    return query select 'not_found'::text, null::uuid, null::text, null::text, null::text, null::text, null::boolean;
    return;
  end if;

  -- One at a time, so requests sent together can't slip past the limits.
  perform pg_advisory_xact_lock(hashtextextended('invite_emails', 0));
  delete from private.invite_emails e where e.sent_at < now() - interval '1 day';
  if exists (select 1 from private.invite_emails e
             where e.owner_id = p_user_id and e.email = v_email and e.sent_at > now() - interval '1 minute') then
    return query select 'wait'::text, null::uuid, null::text, null::text, null::text, null::text, null::boolean;
    return;
  end if;
  -- Per day: 3 from one owner to one address, 5 to one address from anyone,
  -- 20 from one owner, and 150 in all, which leaves room in the mail
  -- service's allowance for sign-in emails.
  if (select count(*) from private.invite_emails e where e.owner_id = p_user_id and e.email = v_email) >= 3
     or (select count(*) from private.invite_emails e where e.email = v_email) >= 5
     or (select count(*) from private.invite_emails e where e.owner_id = p_user_id) >= 20
     or (select count(*) from private.invite_emails e) >= 150 then
    return query select 'limit'::text, null::uuid, null::text, null::text, null::text, null::text, null::boolean;
    return;
  end if;

  insert into private.invite_emails (owner_id, email) values (p_user_id, v_email) returning id into v_send;
  return query
    select 'ok'::text, v_send, v_email, left(v_server, 80), left(coalesce(p.display_name, ''), 80), coalesce(u.email, '')::text,
           exists (select 1 from auth.users x where lower(x.email) = v_email and x.email_confirmed_at is not null)
    from auth.users u left join public.profiles p on p.id = u.id
    where u.id = p_user_id;
end;
$$;
revoke execute on function public.begin_invite_email(uuid, uuid) from public, anon, authenticated;
grant execute on function public.begin_invite_email(uuid, uuid) to service_role;

-- The mail service refused it: don't count it.
create function public.cancel_invite_email(p_send_id uuid)
returns void
language sql
volatile
security definer
set search_path = ''
as $$ delete from private.invite_emails where id = p_send_id; $$;
revoke execute on function public.cancel_invite_email(uuid) from public, anon, authenticated;
grant execute on function public.cancel_invite_email(uuid) to service_role;
