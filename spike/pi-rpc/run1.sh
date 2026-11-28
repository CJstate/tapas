set -e
# The same environment the app's own pi runs in.
export $(tr '\0' '\n' < /proc/1/environ | grep -E '^(PATH|CONDA_PREFIX)=')
mkdir -p /home/user/rpc-spike && cd /home/user/rpc-spike
pi --version >&2
( printf '%s\n' '{"id":"s1","type":"get_state"}'
  printf '%s\n' '{"id":"p1","type":"prompt","message":"Write a file hello.py that prints the word hello, run it with python or node if python is missing, and tell me in one sentence what it printed."}'
  sleep 75
  printf '%s\n' '{"id":"m1","type":"get_messages"}'
  printf '%s\n' '{"id":"s2","type":"get_state"}'
  sleep 2 ) | pi --mode rpc 2>/tmp/rpc1.err
echo "exit $?" >&2; head -c 600 /tmp/rpc1.err >&2
