# Account/Book 9개 operation contract draft 연결

상태: **계약 검토 초안·runtime 미연결**. [Context OpenAPI draft](https://github.com/refinvest-dev/context/blob/8a6b5823583623ec8619d6846761bc2dae4d960b/openapi/drafts/trading-review-account-book.yaml),
[ADR-075 DRAFT](https://github.com/refinvest-dev/context/blob/8a6b5823583623ec8619d6846761bc2dae4d960b/docs/DECISIONS.md), [정책/범위 리뷰](https://github.com/refinvest-dev/context/blob/8a6b5823583623ec8619d6846761bc2dae4d960b/docs/TRADING_REVIEW_ACCOUNT_BOOK_API_DESIGN_DRAFT.md)가 제품 계약 후보의 소유 문서다.
기준 context 병합 revision `8a6b5823583623ec8619d6846761bc2dae4d960b`, Go `f5f86488bf5c075560a931ac688f45730b6718a9`. 기존 public/Compute·ADR-074 두 GET은 그대로다.

## 구체화한 범위

| 동작 | 현재 draft의 연결 |
|---|---|
| Account create/get/list/delete | 기존 public 의미를 내부 후보에 매핑, 생성 201/조회 200/삭제 접수 202 |
| Book create/get/list/delete | parent chain/current Guard·read/create/delete, archive/replay 정책 후보 |
| 삭제 request status | 기존 public polling 연결 보완. Root ACTIVE/존재와 별도인 request owner control query |

서비스 credential AND 사용자 위임, account-book audience/profile·operation별 scope, 기존 public operationId
멱등 namespace, no-store, 오류/응답·optional Book 이름/pointer는 draft에 선언한 검토안이다.
x-required-user-scope 등 vendor extension은 **Go verifier/handler의 구현이 아니다**. Go route를 mount하거나
기존 read-only audience에 write를 허용하지 않는다. JWT 발급/철회/authority·키 운영/HTTP 연결은 남아 있다.

## 최초 계약 초안의 정적 검증과 미실행의 구분

- Context checker: 9개 operation/refs, credential AND·scope/namespace/control·비활성 gate,
  91 request/response examples, 25 schema positive/negative 사례, 9개 위험 계약 변이 거절.
- schema는 required/null/잘못된 enum·큰 ID의 number 입력·unknown owner field·[]/false·nullable failure 등을 검사한다.
- int64 문자열의 upper bound·IANA catalog·현재 소유권/삭제·wrong JWT scope·commit UNKNOWN은 schema만으로
  증명되지 않는다. 6개 semantic plan은 **실행하지 않은 계획**이다.
- integration의 49개 정책/실제 PowerShell gate 회귀·9개 publisher·2개 migration 도구 검사와 Core 문서
  snapshot 동기화는 서버 E2E·사용자 DB/migration의 실행 증거가 아니다.

## 저장소 연결과 선행 의존성: 최초 반영 이력

새 파일은 context가 소유하고 integration은 정확한 이름 하나의 Core 복제/정적 gate만 소유한다.
기존 public/Compute·두 GET draft·Member authority draft의 내용은 보존했다. Go는 정본 snapshot 자동화가
아직 없으므로 후보 commit URL로 참조하고 새 wire를 로컬에서 독자적으로 정의하지 않는다.

1. [Core 기존 정책 snapshot PR](https://github.com/refinvest-dev/core-api/pull/125): 이미 merge된 Context #51 문서/표식 동기화.
2. [integration mapping PR](https://github.com/refinvest-dev/integration/pull/55): 새 draft의 정확한 분류·비활성/누락 거절, 이전 Context에도 적용 가능.
3. [Context contract PR](https://github.com/refinvest-dev/context/pull/52): 선행 mapping이 main에 없으면 impact planner가 새 파일을 Unclassified로
   거절할 수 있다. 실패를 무시하지 않고 선행 반영 후 재실행한다.
4. Context merge 뒤 새 draft/ADR/설계 문서의 Core snapshot은 다시 별도로 전파한다.

고정 SHA 후보 CI의 성공과 기본 sibling-main CI의 실패/복구를 각각 보고한다. 후보 검사가 사람의 PR merge나
전체 main 동기화·route 활성화·채택 상태를 대신하지 않는다.

## Impact preview의 실패 전파 보완

Context impact job은 planner의 Unclassified 오류를 tee 파이프라인이 숨겨 성공으로 표시하는 문제가 있었다.
실제 로그와 합성 planner exit 23으로 재현하고 pipefail 및 shell block 회귀 2개를 Context PR에서 추가했다.
새 profile/서버 구현이 아니라 CI 오류 전파 수정이며, 수정 뒤 드러난 선행 mapping 실패를 무시하지 않는다.
정적 계약 CI와 기본 main snapshot drift·고정 SHA 후보 검사 결과를 각각 확인한다.

## 다음 단계

[잔여 결정 리뷰](account-book-decisions.md)의 우선안을 이번 schema/사례와 대조해 제품 채택 범위를
리뷰하고, profile/오류 중계·legacy/consumer·Guard/삭제 control·ID/DB gate에 필요한 증거를 좁힌다.
구체 schema 초안을 작성한 상태이며 새 Store·Use Case·HTTP·Worker 구현 전환은 아니다.
다른 Import/Normalization/Analysis Domain·계약이 완료됐다는 의미도 아니다.

참조: [API 매핑](account-book-api-mapping.md), [Use Cases](account-book-usecases/README.md),
[저장/Tx 설계](account-book-storage/README.md), [현재 구현](../../engineering/IMPLEMENTATION_STATUS.md).


## P01/P02 호환성 리뷰와 전파 복구 증거

[API mapping의 source·계층별 검토](account-book-api-mapping.md#p01p02-소비자-대조-적용할-계층과-mapper-의미)와
[Context 18개 수용 계획](https://github.com/refinvest-dev/context/blob/d9f36bde8b0621e0f28dfab39386d8cc761f1880/docs/TRADING_REVIEW_ACCOUNT_BOOK_API_DESIGN_DRAFT.md#p01p02의-현재-코드소비자-대조와-수용-계획)에 현재 Core/Go/Web 사실과
권장안의 차이를 좁혔다. Book Domain의 ACTIVE-only 삭제 전이·상위 cascade의 archive 허용 차이를 확인했다.
Web 전용 consumer가 검색되지 않은 것은 배포/외부 consumer 호환성 증거가 아니다.
Go의 omitted/null/value 예제는 실제 표준 라이브러리 encode 3개만 확인했으며 HTTP/SQL 검증이 아니다.

최초 의존 PR #125/#55/#52와 후속 [Core #126](https://github.com/refinvest-dev/core-api/pull/126),
[integration #56](https://github.com/refinvest-dev/integration/pull/56)은 병합됐다.
integration main `206ee74e9f6095fad0a0af1660b939a29f666887`의
[Contract sync](https://github.com/refinvest-dev/integration/actions/runs/42614818485)와
[기존 API smoke/Web acceptance](https://github.com/refinvest-dev/integration/actions/runs/42614818294)는 성공했다.
과거 고정 후보 green으로 main 성공을 대신한 것이 아니다.
수정된 main의 [새 자동 전파](https://github.com/refinvest-dev/integration/actions/runs/42615093738)도
propagate/candidate-sync/candidate-smoke 성공을 확인했다. [완료 collector](https://github.com/refinvest-dev/integration/actions/runs/42616075930)에서도 outcome=success/freshness=current와 실제 5개 checkout SHA·clean worktree를 확인했다. snapshot 변경이 없어 새 PR 생성/기존 PR 갱신 없이 main 조합을 검증했으며, 과거 bot PR #122가 최신으로 갱신됐다는 뜻은 아니다. 정본이 바뀌면 새 Context SHA로 재동기화·검증한다.

이번 P01/P02 리뷰는 Context 문서 후보 변경이므로 merge 뒤 Core 문서 snapshot 전파가 다시 필요하다.
이전 전파 성공을 이 새 후보의 동기화/정책 채택·Go 구현 증거로 재사용하지 않는다.


## P03/P04 오류·인증·수명 후속 리뷰

[Context 후속 계약 후보](https://github.com/refinvest-dev/context/blob/977d16a13af86aca4974b5c57b84e1303730a75a/docs/TRADING_REVIEW_ACCOUNT_BOOK_API_DESIGN_DRAFT.md#p03p04-오류인증수명-경계-리뷰)와
[Go의 계층별 적용](account-book-api-mapping.md#p03p04-오류인증실행-수명-적용-지점)에 오류 원인→public 중계·
안전한 메시지·trace와 Member/caller·deadline·취소 경계를 구체화했다. 20개 새 수용 계획은 미실행이다.
ListAccounts의 404/410을 제거하고 CreateAccount replay의 404를 보완한 **미채택 내부 OpenAPI 후보**는
[이 revision](https://github.com/refinvest-dev/context/blob/977d16a13af86aca4974b5c57b84e1303730a75a/openapi/drafts/trading-review-account-book.yaml)이며, 위 8a6b58 기준 최초 schema와 구분한다. 기존 public/Compute·두 GET·Member authority schema는 보존했다.
후속 정적 checker는 9개 operation, 90개 request/response example, 25개 schema 사례와
12개 위험 변이를 검사했다. 원래 초안의 응답 범위 불일치도 먼저 실패로 재현했다.

기존 authority 실험은 old read-only profile에 한정된다. 새 쓰기 profile/철회 linearization·issuer/registry와
P03 public 502/504·message/trace 중계를 채택·구현했다고 하지 않는다. request 취소와 생성 commit/삭제
durable 접수·Worker 수명을 구분하며, 다음은 T01~T03의 fence/Tx·삭제 control/overlap·T04/T05의
ID/metadata·실제 legacy 증거를 구체화한다. 새 Store/Use Case/HTTP 구현은 시작하지 않는다.


직전 P01/P02의 Context #53은 `4e3bb1923af280a099a7a3dc0d105a7991d0a4e5`로 병합됐고,
[자동 전파](https://github.com/refinvest-dev/integration/actions/runs/42618027879)와 [완료 collector](https://github.com/refinvest-dev/integration/actions/runs/42619033633)는 해당 후보 조합의 success/current를 기록했다.
이 실행에서 [Core #122](https://github.com/refinvest-dev/core-api/pull/122)는
`9edf0c51f02eee38c8faa4ea57fd98be2dc99fec`로 갱신됐다. 앞 절의 과거 head 주의와 구분하며,
이번 P03/P04 후보까지 포함된 것으로 오인하지 않는다. 현재 Core PR 상태·head/base와 Context가 바뀌면
그 새 조합으로 다시 확인해야 한다.
