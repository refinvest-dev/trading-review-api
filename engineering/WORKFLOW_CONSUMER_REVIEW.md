# Workflow consumer 통합 검토 기록

상태: source/문서 리뷰, 2026-11-14. Context [PR](https://github.com/refinvest-dev/context/pull/67)의 `80432eace1f999f907eac2a7d6481624fc92bc09`를
[Go 판정](../docs/design/workflow-consumer-review.md)에 고정 연결했다. ADR-079/WP01~04는 미채택이다.

## 시작 기준

| 저장소 | local HEAD = 조회한 remote main |
|---|---|
| Context | `b3b8a4752219f3462c8528940fd5355fc1dddc0d` |
| Go | `e29ad66917443196be3441d7a91d06a28757f082` |
| Core | `90e4ca8bef9ff18733af5d44db41b5153e46e466` |
| Compute | `113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963` |
| Web | `9354dfe321ee8543c10e0914249f06d6643ca6db` |
| integration | `4943467af64c9686a379f27d3ea6dbe51661e834` |

Context #66·Go #61의 병합과 정확 PR head CI 성공을 API로 확인했다. agent는 merge를 수행하지 않는다.
사용자 수정/untracked와 환경 파일은 보존했다. source/설계는 고정 commit으로 읽고 integration에 제품 정본을 복제해 관리하지 않는다.

## 전파 확인

[Core snapshot #132](https://github.com/refinvest-dev/core-api/pull/132) head `0663b746e518e35d664a9a32cad35a0e299366cc`의
새 draft pair를 포함한 snapshot9개와 revision marker가 시작 Context main과 text 정책상 일치했다.
해당 head의 [Core CI](https://github.com/refinvest-dev/core-api/actions/runs/43449067745/job/131966140681)도 성공했다.
snapshot apply/merge는 하지 않았다. open PR의 contents·CI와 main 일치를 구분한다.

실행한 local `scripts/verify-contract-sync.ps1 -IncludeWeb`은 Core main의 Reprocessing spec 누락으로 exit1이었다.
이 실패를 무시해 새 E2E를 실행하지 않았다. 해당 source 조합의 실패이며 모든 후속 remote main 상태의 영구 판정은 아니다.
이번 Context 문서 merge 뒤 자동 snapshot PR이 새 revision으로 갱신될 수 있으므로 최신 head/refs/docs/marker와 sync를 다시 확인한다.

## source 리뷰 결과

| 대조 | 결과 |
|---|---|
| 선언/실제 구현 | Core429개 source에서 count/checklist22줄, Web93/Compute172/Go41개 조사 범위에 재처리 키워드 미발견. inventory/기존 route·Go probe/Query와 함께 읽음 |
| legacy/key/receipt | 저장된 다른 명령의 resource_id/fingerprint를 새 원 admission receipt로 간주하지 않음. 실제 Reprocessing DB/history·외부 consumer는 미조사 |
| 불명 source | 필수 source pin/lineage와 recorded422의 공백을 fake default/미기록 business 오류로 해결하지 않고 source profile 제품 조건으로 남김 |
| Web/Core | 일반 client의 오류 필드 축약·401 refresh·abort/status0·성공 cast와 Core 기존 오류/advice 차이. 새 relay/client 검증 필요 |
| child/Compute | parent full tuple와 child별 좁은 Target/hash·strict extra·실행 surface 분리. raw wire 재사용은 동등성 검증 후 판단 |
| 유지할 경계 | 원 accepted Session·기존 ID/token/hash·same actual Tx/private pair·ACK/actual absence·현재 권위/단일 writer |

검색은 tracked HEAD의 경로/확장자를 제한한 텍스트 inventory이며 완전한 도달성/운영 미존재 증명이 아니다.
shared Analytics ACK 처리가 있음을 별도 source로 확인했다. ACK 부재와 Analytics actual-absence 계약 공백을 혼동하지 않는다.
단지 이름이 비슷한 타입/인터페이스 때문에 같은 contract로 alias하거나 구현을 새로 만드는 방식은 권장하지 않는다.

## 검사와 미실행

Context 변경 Markdown7개·상대 링크85개·anchor1개·고정 source37개와 보호 파일20개를 확인했다.
기존 Markdown 회귀3개·Analytics 정적 계약 검사(local links327 resolved)를 통과했다.
Go 변경 Markdown10개·상대 링크371개·anchor7개·고정 source11개, 전체 Markdown191개·상대 링크1221개를 확인했다.
source/공백/허용 범위·보호 파일 검사를 통과했고 로컬 `workflow-consumer-verification-*.json`에 정확 수치를 기록한다.
이전 OpenAPI의 152 예제 검증/177 schema 사례/24 변이를 새 semantic 수용으로 세지 않는다. 이번에는 schema/checker/hash/vector를 수정하지 않았다.

Context candidate의 read-only 전파 계획은 local Core90e4 기준 누적10개(add4/update6/delete0)다. 앞선 미반영 draft pair/문서도 포함하며 이번 Context 변경 자체는 Markdown7개다.
snapshot apply는 하지 않았고 Context 정확 PR head의 contract2개·preview 성공/dispatch skipped를 확인했다. Go PR head CI는 별도 확인한다.
실제 DB/운영/로그 inventory·
schema consumer round-trip/새 vector·JWT/HTTP/현재 authority/Member-commit 선형화·SQL/경합/UNKNOWN·private child/Compute/Finding·
ACK/수명/Analytics actual absence·Worker/부하·DB/ID/단일 writer/backup restore·새 업무 E2E는 미실행이다.
WR-DRAFT-01~14·TR-ACC·기존 WUC/WFP 계획은 완료 처리하지 않았다. ADR-073/AP/LP/삭제 control도 미채택이다.

다음은 identity/full binding·원 admission receipt·불명 source profile 계약 상세화다.
정확 projection/receipt·지원 범위를 검토하고 필요한 vector/호환 profile을 정한 뒤 명시한 채택/첫 구현 범위를 별도로 확정한다.
이번 검토만으로 업무 구현을 시작하지 않는다.
