export $(tr '\0' '\n' < /proc/1/environ | grep -E '^(PATH|CONDA_PREFIX)=')
cd /home/user/rpc-spike
echo '=== ABORT' 
( printf '%s\n' '{"id":"p1","type":"prompt","message":"Write a 600 word essay about tapas, the Spanish food. Do not use tools."}'
  sleep 6
  printf '%s\n' '{"id":"a1","type":"abort"}'
  sleep 4
  printf '%s\n' '{"id":"p2","type":"prompt","message":"Reply with the single word: ready"}'
  sleep 1
  printf '%s\n' '{"id":"p3","type":"prompt","message":"second prompt while streaming, no streamingBehavior"}'
  sleep 15
  printf '%s\n' '{"id":"s1","type":"get_state"}'
  sleep 1 ) | pi --mode rpc --session-id 11111111-2222-4333-8444-555555555555 2>/tmp/rpc2.err
echo '=== REOPEN'
( printf '%s\n' '{"id":"s1","type":"get_state"}' '{"id":"m1","type":"get_messages"}' '{"id":"bad","type":"nope"}'; printf 'not json\n'; sleep 3 ) | pi --mode rpc --session 11111111-2222-4333-8444-555555555555 2>/tmp/rpc3.err
echo '=== FILES'
find /home/user/.pi/agent/sessions -type f | sed 's/^/FILE /'
echo "ERR2 $(head -c 300 /tmp/rpc2.err)"; echo "ERR3 $(head -c 300 /tmp/rpc3.err)"
