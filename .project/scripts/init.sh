#!/usr/bin/env bash


if [ -n "${GLUE_SERVER__BASE}" ]; then
echo "generate CLAUDE.md ..."
curl -s -X POST "${GLUE_SERVER__BASE}/api/registry/template" \
    -H "Authorization: Bearer ${GLUE_SERVER__TOKEN}" \
    --data-binary @${AGENT_WORKSPACE}/.project/glues/CLAUDE.glue.md > ${AGENT_WORKSPACE}/CLAUDE.md
cat CLAUDE.md > AGENTS.md
fi

echo "> 你的工作空间:${AGENT_WORKSPACE},每个用户都有自己的工作空间(git worktree),你只能修改你工作空间目录下负责的内容,不要另外创建分支。" > ${AGENT_WORKSPACE}/CLAUDE.local.md
if [ -e "${AGENT_WORKSPACE}/.project/roles/${AGENT_ID}.md" ]; then
   echo "generate CLAUDE.local.md ..."
   echo "@.project/roles/${AGENT_ID}.md" >> ${AGENT_WORKSPACE}/CLAUDE.local.md
fi
