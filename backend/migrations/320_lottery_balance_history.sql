-- 仅补已到账奖励的兑换记录，不重复发钱、不增加充值或邀请返利。
DO $$
BEGIN
    IF EXISTS (
        SELECT 1 FROM lottery_draws
        WHERE status='fulfilled' AND prize->>'type'='balance'
          AND (NOT won OR fulfilled_at IS NULL OR (prize->>'amount') IS NULL
               OR (prize->>'amount')::numeric <= 0)
    ) THEN
        RAISE EXCEPTION 'invalid fulfilled lottery balance source';
    END IF;

    IF EXISTS (
        WITH sources AS (
            SELECT 'LOTTERY-D-' || id::text AS code, 'lottery_reward' AS type,
                   (prize->>'amount')::numeric AS value, user_id,
                   fulfilled_at AS stamp
            FROM lottery_draws
            WHERE status='fulfilled' AND won AND prize->>'type'='balance' AND (prize->>'amount')::numeric > 0
            UNION ALL
            SELECT 'LOTTERY-E-' || id::text, 'lottery_exchange', balance, user_id, created_at
            FROM lottery_exchanges
            WHERE status='fulfilled' AND reward_type='balance' AND balance > 0
        )
        SELECT 1 FROM sources s JOIN redeem_codes r ON r.code=s.code
        WHERE r.type IS DISTINCT FROM s.type OR r.status IS DISTINCT FROM 'used'
           OR r.used_by IS DISTINCT FROM s.user_id OR r.value IS DISTINCT FROM s.value
           OR r.used_at IS DISTINCT FROM s.stamp OR r.created_at IS DISTINCT FROM s.stamp
           OR r.group_id IS NOT NULL OR r.expires_at IS NOT NULL
    ) THEN
        RAISE EXCEPTION 'lottery balance history source conflict';
    END IF;

    INSERT INTO redeem_codes (code,type,value,status,used_by,used_at,created_at,notes)
    SELECT 'LOTTERY-D-' || d.id::text,'lottery_reward',(d.prize->>'amount')::numeric,'used',
           d.user_id,d.fulfilled_at,d.fulfilled_at,
           '幸运抽奖获得：' || COALESCE(d.prize->>'name','余额奖励')
    FROM lottery_draws d
    WHERE d.status='fulfilled' AND d.won AND d.prize->>'type'='balance' AND (d.prize->>'amount')::numeric > 0
      AND NOT EXISTS (SELECT 1 FROM redeem_codes r WHERE r.code='LOTTERY-D-' || d.id::text);

    INSERT INTO redeem_codes (code,type,value,status,used_by,used_at,created_at,notes)
    SELECT 'LOTTERY-E-' || e.id::text,'lottery_exchange',e.balance,'used',
           e.user_id,e.created_at,e.created_at,
           '幸运抽奖碎片兑换：' || e.fragments::text || ' 个' || e.source_fragment_name
    FROM lottery_exchanges e
    WHERE e.status='fulfilled' AND e.reward_type='balance' AND e.balance > 0
      AND NOT EXISTS (SELECT 1 FROM redeem_codes r WHERE r.code='LOTTERY-E-' || e.id::text);
END $$;
