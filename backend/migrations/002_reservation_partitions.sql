DO $$
DECLARE
  partition_start DATE := date_trunc('month', current_date)::date;
  partition_end DATE;
  partition_name TEXT;
BEGIN
  FOR month_offset IN 0..2 LOOP
    partition_start := (date_trunc('month', current_date) + (month_offset || ' months')::interval)::date;
    partition_end := (partition_start + interval '1 month')::date;
    partition_name := format('reservation_%s', to_char(partition_start, 'YYYY_MM'));
    EXECUTE format(
      'CREATE TABLE IF NOT EXISTS %I PARTITION OF reservation FOR VALUES FROM (%L) TO (%L)',
      partition_name, partition_start, partition_end
    );
  END LOOP;
END $$;
