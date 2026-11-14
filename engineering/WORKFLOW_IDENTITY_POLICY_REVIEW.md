# Workflow identity/hash 정책 논의 검토 기록

상태: **순차 논의 ① 미채택 후보**, 2026-11-14. Context [PR](https://github.com/refinvest-dev/context/pull/68)의 `8d30471969ff75882ebe9107a9353987da919e62`를
[Go 연결](../docs/design/workflow-identity-policy-review.md)에 고정했다. 이번은 source/Markdown 검토이며 hash 구현이나 정책 채택이 아니다.

## 시작 기준과 전파

| 저장소 | local HEAD = 조회한 remote main |
|---|---|
| Context | `0c1bf45e2bb74dbb63d971bd494b493419587d54` |
| Go | `b3aaab7e09acdf320746feb3c01d6d69c97ba654` |
| Core | `f9684fb82b0572a6bcb24ed64d787d2e9e1ee54a` |
| Compute | `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963` |
| Web | `9354dfe321ee8543c10e0914249f06d6643ca6db` |
| integration | `4943467af64c9686a379f27d3ea6dbe51661e834` |

Context #67·Go #62의 병합과 정확 PR head CI를 확인했다. 앞선 Core #132도 병합됐다.
[Core #133](https://github.com/refinvest-dev/core-api/pull/133)은 head `a2eb1763449dde1b9265e5d6939077423ac6ae37`에서
[CI](https://github.com/refinvest-dev/core-api/actions/runs/43466930605/job/132028441116) 성공·미병합을 확인했다.
이는 최신 모든 main의 snapshot 일치나 업무 구현/배포 증거가 아니다.

실행한 Core `verify-context-doc-sync.ps1 -ContextPath Context`는 시작 Core main의 문서 불일치로 exit1이었다.
이번 전체 contract sync·새 E2E는 실행하지 않았고 snapshot apply/merge도 하지 않았다.
이 문서가 Context에 반영되면 열린 자동 snapshot PR이 최신 SHA로 갱신될 수 있다. 정확 source/head·refs/docs/marker를 다시 검증한다.
Web 포함 E2E 전에는 integration `verify-contract-sync.ps1 -IncludeWeb`이 선행한다.

## 검토한 후보와 경계

| 항목 | 기록한 판단 |
|---|---|
| Member/ownerId | 현재 소유 Member·Book 검증 facts와 actor/service를 구분. ownerScope의 byte 의미가 이미 같다고 증명하지 않음 |
| 신규 string/null | numeric ID/optional 생략과 다른 digest 가능. 일곱 key·정렬/UTF-8 recipe는 아직 미채택 |
| 기존 key/profile | 원 bytes/key/receipt를 유지하고 임의 rehash·profile별 중복 실행/충돌 우회 금지 |
| Go 소유권 | 업무 root/검증은 Record, Snowflake 기술은 platform. typed facts/pure 함수·작은 소비자 능력·모듈 경계 유지 |
| 뒤 논의 | ② binding·③ receipt·④ source pin 처리와 No-Run/새422 대안은 채택하지 않음 |

canonical Versioning/Persistence의 기존 식·active/draft OpenAPI·Compute·hash/vector·Go 업무 source는 수정하지 않았다.
새 root/profile literal·schema·hash 함수·golden digest·package·SQL/DDL/환경 설정을 만들지 않았다.

## 검사와 미실행

Context 변경 Markdown7개·상대 링크87개·anchor1개·고정 source22개, 보호 파일20개 보존을 확인했다.
기존 Markdown 회귀3개·Analytics 정적 계약 검사(local links332 resolved)를 통과했다.
Go 변경 Markdown10개·상대 링크384개·anchor7개·고정 source5개, 전체 Markdown193개·상대 링크1242개를 검사했다.
공백/허용 범위·보호 파일20개 보존도 통과했으며 로컬 `reprocessing-identity-policy-verification-*.json`에 기록했다.
새 recipe의 hash/vector 검증으로 이 결과를 바꿔 보고하지 않는다. local 기록은 ignored helper/evidence이며 제품 정본의 복제 관리 체계가 아니다.

Context candidate의 read-only 전파 계획은 위 local Core main 기준 add2/update6, 총8개 문서/marker 변경을 제시했다.
이는 앞선 미전파 변경도 포함한 계획이며 적용하지 않았다. Context 정확 PR head의 preview·contract2개는 성공, dispatch는 skipped였다.
Go 정확 PR head CI는 PR 생성 후 별도로 확인한다. 원 legacy bytes·DB/운영/로그 inventory·
새 vector/consumer byte 일치·명시 정책 채택·SQL/경합/UNKNOWN·HTTP/JWT/authority/Member 선형화·Compute/child/private·
ACK/수명/actual absence·DB/ID/단일 writer/backup 인계·새 업무 E2E와 WR-DRAFT-01~14 semantic assertions는 미실행이다.

후속은 ① 채택 범위 확인과 ② binding 논의다. recipe·legacy/child 경계가 정해지면 필요한 vector/이관·기존 수용을 연결한다.
일반적인 다음 작업 요청을 정책 동의/구현 전환으로 확대하지 않는다. agent는 main push·merge·force-push를 수행하지 않는다.
