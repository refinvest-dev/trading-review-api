# Owner Query 인증 정책 채택 리뷰

상태: 2026-11-23 Context ADR-086의 좁은 채택 연결. 문서/정적 검사와 production 수용을 구분한다.

## 기준과 범위

- [Context 정책/고정 commit](https://github.com/refinvest-dev/context/blob/e8bfeadcafac1f03031b12ad2028b8c7a1d57b6f/docs/TRADING_REVIEW_OWNER_QUERY_AUTH_POLICY.md): 두 metadata 단건 GET의 인증·JWT·authority·오류/키 운영 원칙.
- Context source commit: `e8bfeadcafac1f03031b12ad2028b8c7a1d57b6f`.
- [Core 조사 source](https://github.com/refinvest-dev/core-api/tree/6ff004abb48bb33f8ad9b4122b9542f7285e1e7e): 브라우저 HS256·access familyId 부재·refresh-family logout·Member id/role/createdAt을 재확인했다.
- Go의 기존 [Core 구현 계획](CORE_AUTHORITY_IMPLEMENTATION_PLAN.md)·[적용 설계](../docs/design/owner-query-auth-policy.md)를 연결한다.

## 재검토 결과

서비스 인증과 사용자 위임을 함께 요구하고, 위임 actor를 실제 caller에 binding한다. Member의 현재
authority와 Go의 resource Guard는 별도이며 fail-closed로 연결한다. Core callback은 외부 I/O이므로
Tx 밖에 있고 기존 proxy가 authority 처리 자원을 잡고 대기하지 않아야 한다.

원 ADR-074는 scope가 넓고 source/실험 조건을 섞기 쉬워 ADR-086에서 두 GET의 보안만 분리 채택했다.
TTL60초·leeway5초·JWT4096bytes와 authority의 binding/상한·오류 registry는 확정했다. 요청 timeout
수치와 운영 retirement 창은 측정 전 후보이며, 실험의 key 상한/개수·자체 parser는 채택하지 않았다.

새 read scope를 목록/쓰기·Worker에 적용하지 않는다. Book archive는 ADR-083, 생성/Import·재처리
정책과 공개 schema/ID/hash/key는 각 정본을 유지한다. internal auth 실패의 public502 mapping은
두 GET에만 적용하며 재처리 원문 보존 중계를 전역 변경하지 않는다.

## 검증과 실행하지 않은 범위

Context의 Owner Query·Member Authority·Account/Book·Import·Analysis·Reprocessing 기존 정적 검사와
Markdown 링크 회귀를 실행했다. 두 YAML은 기존 draft/runtime false를 유지하며 scoped policy reference만
연결했다. 계약 snapshot의 read-only 영향 계획과 변경 문서 링크/anchor·고정 source·공백/범위·사용자 파일 보존을 검사한다.
이 검사는 JWT/DB authority·HTTP runtime을 검증하지 않는다. 상세 실행 수치는 로컬 검사 기록과 PR에 남긴다.

Go production code·HTTP/Worker route·migration·secret/env·배포 설정은 변경하지 않는다. 새로운 Go 업무
테스트나 E2E·Core issuer 서명·차단 commit·key rotation·callback 부하를 실행한 것이 아니다.
기존 Go RSA/TLS 실험의 결과를 실제 Core/운영 수용으로 해석하지 않는다. Main은 health-only 상태를 유지한다.

정책 채택은 사용자 확정 요청에 근거한다. merge/CI로 채택을 추론하지 않으며 실제 수용/활성화는
[ADR-0007](../docs/adr/0007-capability-startup-and-activation.md)과 선택 업무의 기존 인계 gate를 따른다.
