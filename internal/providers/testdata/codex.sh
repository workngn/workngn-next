#!/bin/sh
set -eu
[ -z "${OPENAI_API_KEY:-}" ] && [ "$HOME" != "$CODEX_HOME" ] || exit 9
case "$*" in
 --version) echo 'codex-cli 0.180.0-alpha.5.1'; exit;;
 *--forced-login-method\ chatgpt*--print-startup-config*) echo '{"appServerVersion":"0.180.0-alpha.5.1","configRequirements":{"requirements":{"allowedLoginMethods":["chatgpt"],"allowLocal":true}}}'; exit;;
 *--forced-login-method\ chatgpt*) ;;
 *) exit 5;;
esac
mode=$(cat "$CODEX_HOME/testcase" 2>/dev/null || true)
count=0
while read -r line;do
 id=$(echo "$line" | sed -n 's/.*"id":\([0-9][0-9]*\).*/\1/p')
 case "$line" in
 *'"initialize"'*) result="{\"userAgent\":\"workngn/0.180.0-alpha.5.1 (test)\",\"codexHome\":\"$CODEX_HOME\"}";;
 *'"initialized"'*) continue;;
 *'"config/read"'*) result='{"config":{"model_provider":"openai","forced_login_method":"chatgpt","cli_auth_credentials_store":"file","web_search":"disabled","approval_policy":"never","sandbox_mode":"read-only","check_for_update_on_startup":false,"features":{"apps":false,"plugins":false,"hooks":false,"multi_agent":false,"browser_use":false,"computer_use":false,"image_generation":false,"shell_tool":false,"unified_exec":false},"chatgpt_base_url":"https://chatgpt.com/backend-api/","model_providers":{},"mcp_servers":{},"plugins":{},"marketplaces":{},"profiles":{}},"layers":[{"name":{"type":"sessionFlags"},"config":{"model_provider":"openai","forced_login_method":"chatgpt","cli_auth_credentials_store":"file","web_search":"disabled","approval_policy":"never","sandbox_mode":"read-only","check_for_update_on_startup":false,"features":{"apps":false,"plugins":false,"hooks":false,"multi_agent":false,"browser_use":false,"computer_use":false,"image_generation":false,"shell_tool":false,"unified_exec":false}}},{"name":{"type":"user"},"config":{}},{"name":{"type":"system"},"config":{}}]}';;
 *'"account/login/start"'*)
 echo "{\"id\":$id,\"result\":{\"type\":\"chatgpt\",\"loginId\":\"id\",\"authUrl\":\"https://auth.openai.com/oauth/authorize?test=1\"}}"
 echo '{"method":"account/login/completed","params":{"loginId":"id","success":true}}'
 mode=authorized
 continue;;
 *'"account/read"'*) count=$((count+1)); result='{"account":{"type":"chatgpt","email":"private@example.invalid","planType":"plus"},"userId":"privateID","requiresOpenaiAuth":true}'
 case "$mode:$count" in
  login:*) result='{"requiresOpenaiAuth":true,"account":null}';;
  api:*) result='{"requiresOpenaiAuth":true,"account":{"type":"apiKey"}}';;
  changed:2|changedafter:3) result=$(echo "$result" | sed 's/privateID/otherID/');;
 esac;;
 *'"thread/start"'*) case "$line" in *'"isolatedDynamicTools":true'*) ;; *) exit 3;; esac
 result="{\"isolatedDynamicTools\":true,\"thread\":{\"id\":\"th\",\"ephemeral\":true,\"environments\":[],\"modelProvider\":\"openai\"},\"modelProvider\":\"openai\",\"model\":\"test-model\",\"cwd\":\"$PWD\",\"sandbox\":{\"type\":\"readOnly\",\"networkAccess\":false},\"approvalPolicy\":\"never\",\"instructionSources\":[]}";;
 *'"turn/start"'*) touch "$CODEX_HOME/called"
 if [ -f "$CODEX_HOME/expected" ]; then
  want=$(cat "$CODEX_HOME/expected")
  case "$line" in *"$want"*) ;; *) exit 6;; esac
 fi
 answer='Brief text.'
 case "$mode" in
  task) answer='Reminder: our meeting starts at noon.';;
  taskrevision) answer='Book club meets at noon in the library.';;
  longtask) answer=$(head -c 15001 /dev/zero | tr '\000' x);;
  controltask) answer='unsafe\u0001text';;
  coordinated) answer='[[\"web/layout.css\", \".ticket { min-width: 0; overflow-wrap: anywhere; }\\n\"], [\"web/list.css\", \".list { display: grid; }\\n\"]]';;
  partial) answer='[[\"web/layout.css\", \".ticket { min-width: 0; overflow-wrap: anywhere; }\\n\"]]';;
  coordinated-revision) answer='[[\"web/layout.css\", \".ticket { min-width: 0; overflow-wrap: anywhere; }\\n.ticket:focus-visible { outline: 2px solid currentColor; }\\n\"], [\"web/list.css\", \".list { display: grid; }\\n\"]]';;
  edit) answer='.ticket { min-width: 0; overflow-wrap: anywhere; }\n';;
  revision) answer='.ticket { min-width: 0; overflow-wrap: anywhere; }\n.ticket:focus-visible { outline: 2px solid currentColor; }\n';;
  hang) sleep 30;;
  over) head -c 600000 /dev/zero; exit;;
  tool) echo '{"id":5,"method":"item/commandExecution/requestApproval","params":{}}';;
  switch) echo '{"method":"account/updated","params":{}}';;
  bad) echo '{"method":"turn/completed","params":{}}';;
  private) echo '{"error":{"message":"private data"}}';;
 esac
 echo "{\"id\":$id,\"result\":{\"turn\":{\"id\":\"t\",\"status\":\"inProgress\"}}}"
 printf '%s\n' '{"method":"item/completed","params":{"threadId":"th","turnId":"t","item":{"type":"agentMessage","phase":"final_answer","text":"'"$answer"'"}}}'
 echo '{"method":"turn/completed","params":{"threadId":"th","turn":{"id":"t","status":"completed"}}}'
 continue;;
 *) exit 8;;
 esac
 echo "{\"id\":$id,\"result\":$result}"
done
