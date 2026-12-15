UPDATE incident_events
SET service_name = 'service-' || (((id - 1) / 4) % 50)::text,
    severity = CASE (id - 1) % 4
        WHEN 0 THEN 'critical'
        WHEN 1 THEN 'high'
        WHEN 2 THEN 'medium'
        ELSE 'low'
    END
WHERE id BETWEEN 1 AND 200000;

ANALYZE incident_events;
