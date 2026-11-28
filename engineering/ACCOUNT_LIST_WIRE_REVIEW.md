# Account 목록 wire·consumer 정적 검토

기준일:2026-11-28. [적용 설계](../docs/design/account-list-wire-contract.md)·[고정 Context 상세](https://github.com/refinvest-dev/context/blob/04a5b3d7aacb4ed8117eb75b051eb1c76c9823d4/docs/TRADING_REVIEW_ACCOUNT_LIST_WIRE_CONTRACT.md)를 연결한다.
Context `04a5b3d7aacb4ed8117eb75b051eb1c76c9823d4`는 ADR-087의 schema/consumer 상세이며 정책 재채택·runtime 구현/실제 수용 보고서가 아니다.

## 수행한 범위

- public Account 목록 하나의 전용 query/page/item/error schema와 internal 목록 GET, authority scope enum 두 개를 반영했다.
- 다른 public operation·공유 pagination·기존 schema(TradingAccountPage 제외), 단건 두 GET의 parameter/response를 구조 비교로 보존 확인했다.
- 기존 synthetic authority fixture는 byte/hash를 변경하지 않고 schema-valid scope binding mismatch를 별도 확인했다.
- 정적 entrypoint/CI에 목록 reference를 연결했다. 원 query grammar·응답 관계의 reference는 Python이며 실제 Go/Core가 아니다.

| 검사 | 실제 결과 |
|---|---|
| 기존 metadata | 응답 예제16개·거절 mutation5개 통과 |
| 목록 성공 예제 |4개(empty/metadata/out-of-range/large int64 count) 통과 |
| query reference | positive6개·negative25개, 최대 offset214,748,364,700 확인 |
| page reference | shape/ID/숫자/echo/count/정렬/문자열·item cap 거절22개 |
| profile reference | wrong/cross/alias/multiple scope·허용 부재 거절8개 |
| 계약 drift | mutation16개 거절 |
| size reference | item16,384 bytes 경계·100개 compact page1,638,543 bytes·본문2,097,152/cap+1 경계 확인 |
| authority | 목록 scope schema positive·schema-valid scope mismatch2개·미지원 profile5개, 기존 invalid schema4개 통과 |
| 기존 Account/Book DRAFT |9 operation·90 examples·25 schema case·거절 mutation12개 통과 |
| 문서 | Markdown 회귀3개·Context local Markdown 링크556개, 변경 문서 링크/anchor/고정 source 검사 |

## 미실행/제약

signed JWT/실제 Core state·authority RPC·HTTP raw header/body·duplicate JSON member 수신·TLS/streaming/물리 취소·SQL/경합·실제 encoder/heap/부하는 실행하지 않았다.
compact UTF-8 reference 크기를 실제 wire 수신/Go escape 규칙이나 전체 메모리 측정으로 해석하지 않는다.
기존 HTTP/PG/race CI 성공도 새 목록의 구현/AL-A01~12 수용 성공이 아니다.
현재 Go/Core source·SQL/DDL·환경은 수정하지 않았고 consumer snapshot은 직접 apply하지 않았다.

## 다음 gate

Context 변경의 read-only 전파 계획·정확 PR head CI를 확인한다. Context 계약 merge 뒤 Core/Web 등 snapshot/marker를 동기화하고,
E2E 전에 integration 계약 sync를 통과한다. Go/Core 목록 profile/HTTP consumer를 명시 구현한 뒤 AL-A01~12를 실제 경로별로 검증한다.
