-- Only canonical heads and run records. Bound the input before decoding
-- (even a page with no DMs must advance). The state store permits NULs in
-- prose, which jsonb rejects. Mask the escape inside Postgres before parsing.
WITH page AS MATERIALIZED (
    SELECT tenant, key, replace(convert_from(value, 'UTF8'), $$\u0000$$, $$\ufffd$$)::jsonb AS doc
    FROM humagen_state
    WHERE namespace = %(namespace)s AND tenant = %(tenant)s
      AND key > %(after)s AND key < %(end)s
    ORDER BY key LIMIT %(limit)s
), evidence AS (
    SELECT *,
        CASE WHEN %(webhook)s THEN
            coalesce(doc#>>'{trigger,data,slack,channel}', doc#>>'{trigger,data,channel}',
                     doc#>>'{trigger,data,context,slack_channel}',
                     substring(doc#>>'{trigger,channel}' FROM '^slack://[^/]+/([^/?]+)'),
                     doc#>>'{tag,meta,slack_channel}', doc#>>'{tag,source,Path,0}')
        ELSE
            -- threadSource: the surface wins over the session parent.
            coalesce(doc#>>'{surface,channel}',
                     substring(doc#>>'{session,parent}' FROM '^slack://[^/]+/([^/?]+)'))
        END AS slack_channel
    FROM page
    -- Go stores nanoseconds. Truncate before the cast so Postgres cannot
    -- round the last nanosecond of an older thread up to the cutoff.
    WHERE regexp_replace(doc->>'created_at', '([.][0-9]{6})[0-9]+', $$\1$$)::timestamptz < %(before)s
      AND CASE WHEN %(webhook)s THEN
            coalesce(doc->>'origin', doc#>>'{tag,origin}') = 'slack'
            AND coalesce(doc->>'parent','') = ''
          ELSE coalesce(doc#>>'{session,parent}', '') !~ '^github://'
          END
), roots AS MATERIALIZED (
    SELECT tenant, key, doc, doc->>'id' AS id,
           CASE WHEN %(webhook)s THEN coalesce(nullif(doc->>'thread',''), doc->>'id')
                ELSE doc->>'id' END AS thread
    FROM evidence WHERE slack_channel ~ '^D'
), placed AS MATERIALIZED (
    -- Seer.current uses a stored thread's current placement, even when
    -- the run still accounts to its old project.
    SELECT r.*, CASE WHEN %(webhook)s THEN
        replace(convert_from(h.value, 'UTF8'), $$\u0000$$, $$\ufffd$$)::jsonb
        ELSE r.doc END AS head
    FROM roots r
    LEFT JOIN humagen_state h ON %(webhook)s AND h.namespace = 'threads'
        AND h.tenant = r.tenant AND h.key = 't:' || r.thread
), dm AS (
    SELECT *, coalesce(head->>'project', doc->>'project', '') AS project,
           coalesce(nullif(head->>'channel',''), 'general') AS channel,
           coalesce(head#>>'{surface,client}', doc->>'client') AS client,
           CASE WHEN %(webhook)s THEN coalesce(doc#>>'{actor,user}',doc#>>'{tag,actor,user}')
                ELSE head->>'created_by' END AS sender
    FROM placed
    -- A surface root already appears once in the threads pass.
    WHERE NOT (%(webhook)s AND coalesce(head#>>'{surface,channel}',
        substring(head#>>'{session,parent}' FROM '^slack://[^/]+/([^/?]+)'), '') ~ '^D'
        AND regexp_replace(head->>'created_at', '([.][0-9]{6})[0-9]+', $$\1$$)::timestamptz < %(before)s)
), metadata AS (
    SELECT d.*, replace(convert_from(p.value, 'UTF8'), $$\u0000$$, $$\ufffd$$)::json->>'personal_owner' AS owner,
           p.key IS NOT NULL OR d.project = '' AS known_project,
           c.key IS NOT NULL AS known_channel,
           convert_from(m.value, 'UTF8')::jsonb->'members' AS members,
           convert_from(a.value, 'UTF8')::jsonb AS audience,
           convert_from(b.value, 'UTF8')::json->'client' AS host
    FROM dm d
    LEFT JOIN humagen_state p ON p.namespace = 'projects' AND p.tenant = d.tenant
        AND p.key = 'p:' || d.project
    LEFT JOIN humagen_state c ON c.namespace = 'projects' AND c.tenant = d.tenant
        AND c.key = 'c:' || d.project || '/' || d.channel
    LEFT JOIN humagen_state m ON m.namespace = 'projects' AND m.tenant = d.tenant
        AND m.key = 'cm:' || d.project || '/' || d.channel
    LEFT JOIN humagen_state a ON a.namespace = 'session-audiences' AND a.tenant = d.tenant
        AND a.key = d.thread
    LEFT JOIN humagen_state b ON b.namespace = 'clients' AND b.tenant = d.tenant
        AND b.key = d.client
)
-- No raw records, participant identities, Slack addresses or trigger data
-- cross the connection. Return the cursor even for an empty page.
SELECT progress.*, d.key IS NOT NULL AS matched,
       CASE WHEN d.id ~ '^[a-zA-Z0-9_-]{1,100}$' THEN d.id END AS id,
       CASE WHEN d.thread ~ '^[a-zA-Z0-9_-]{1,100}$' THEN d.thread END AS thread,
       CASE WHEN d.project = '' OR d.project ~ '^[A-Za-z0-9][A-Za-z0-9 _-]{0,62}$'
            THEN d.project END AS project,
       CASE WHEN d.client ~ '^[a-z0-9][a-z0-9-]{0,39}$' THEN d.client END AS client,
       CASE WHEN d.head IS NULL AND d.doc->>'channel' ~ '^[a-z0-9][a-z0-9-]{0,39}$'
              THEN d.doc->>'channel'
            WHEN d.channel ~ '^[a-z0-9][a-z0-9-]{0,39}$' THEN d.channel END AS filed_channel,
       d.doc->>'created_at' AS created_at, d.head IS NULL AS run_only,
       jsonb_typeof(d.head->'session') = 'object' AS session,
       jsonb_typeof(d.head->'archive') = 'object' AS archived,
       d.head#>>'{archive,deleted}' IS NOT NULL AS deleted,
       coalesce((d.head->>'moves')::int, 0) AS moves,
       CASE WHEN d.head IS NULL THEN 'no_thread'
            WHEN d.head->>'visibility' IN ('shared','private') THEN d.head->>'visibility'
            ELSE 'unknown' END AS visibility,
       CASE WHEN NOT d.known_project THEN 'unknown'
            WHEN coalesce(d.owner,'') = '' THEN 'non_personal'
            WHEN coalesce(d.sender,'') = '' THEN 'unknown_owner'
            WHEN d.owner = d.sender THEN 'sender_personal'
            ELSE 'other_personal' END AS placement,
       CASE WHEN d.channel = 'general' THEN 'inherits'
            WHEN NOT d.known_channel THEN 'missing'
            WHEN d.members IS NULL THEN 'inherits'
            WHEN d.members IN ('null'::jsonb, '[]'::jsonb) THEN 'closed'
            ELSE 'restricted' END AS channel_access,
       persons.total AS people, persons.sender_present, persons.owner_present,
       persons.channel_possible,
       CASE WHEN d.audience IS NULL THEN 'absent'
            WHEN d.audience->>'kind' = 'direct'
             AND coalesce((d.audience->>'unmapped')::int,0) = 0
             AND d.audience->'members' = jsonb_build_array(d.sender)
             AND coalesce(d.sender,'') <> '' THEN 'sender_only'
            ELSE 'review' END AS reported_audience,
       CASE WHEN d.head#>>'{surface,client}' IS NULL THEN 'none'
            WHEN d.host IS NULL THEN 'unknown'
            WHEN d.host->>'surface' <> 'slack' THEN 'non_slack'
            WHEN (d.host->>'enabled')::boolean AND coalesce(d.host#>>'{slack,machine}','') <> ''
              THEN 'configured' ELSE 'none' END AS host_machine
FROM (SELECT max(key) AS cursor, count(*) AS scanned,
             count(*) FILTER (WHERE jsonb_typeof(doc->'id') IS DISTINCT FROM 'string'
                 OR coalesce(doc->>'id','') = ''
                 OR coalesce(doc->>'created_at','') = '') AS incomplete,
             (SELECT count(*) FROM evidence WHERE %(webhook)s
                 AND coalesce(slack_channel,'') = '') AS unidentified
      FROM page) progress
LEFT JOIN metadata d ON true
LEFT JOIN LATERAL (
    SELECT count(DISTINCT pt->>'name') AS total,
           coalesce(bool_or(pt->>'name' = d.sender), false) AS sender_present,
           bool_or(pt->>'name' = d.owner) AS owner_present,
           bool_or(d.members ? (pt->>'name')) OR EXISTS (
               SELECT FROM jsonb_array_elements_text(nullif(d.members, 'null'::jsonb)) member
               WHERE member ~ '^role:'
           ) AS channel_possible
    FROM jsonb_array_elements(nullif(d.head->'participants','null'::jsonb)) pt
    WHERE pt->>'kind' = 'person'
) persons ON true
ORDER BY d.key
