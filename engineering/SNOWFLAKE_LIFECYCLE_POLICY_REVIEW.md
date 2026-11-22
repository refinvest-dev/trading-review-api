# Snowflake state lifecycle 정책 검토

작성일: 2026-11-23. 기준 Go main `d686063c86cade9404194b4c95fd997b8f461a20`(runtime 리뷰 PR #115 병합).
사용자 재검토·정책 확정 요청에 따라 [ADR-0006](../docs/adr/0006-explicit-snowflake-state-provisioning.md)과
[35번 계약/수용 계획](../docs/architecture/35-snowflake-allocation-lifecycle.md)을 채택했다. 이번 변경은 문서만이다.

## source 대조

| 고정 source | 확인한 사실 / 정책 차이 |
|---|---|
| [allocator](https://github.com/refinvest-dev/trading-review-api/blob/d686063c86cade9404194b4c95fd997b8f461a20/internal/platform/identity/snowflake.go) | New는 무 I/O, Next는 INSERT→FOR UPDATE→DB clock→UPDATE→commit. 정상 Next의 INSERT를 제거할 정책이며 코드는 아직 그대로다 |
| [순수 test](https://github.com/refinvest-dev/trading-review-api/blob/d686063c86cade9404194b4c95fd997b8f461a20/internal/platform/identity/snowflake_test.go) | 형식·경계와 UNKNOWN/cleanup 우선·safe 오류를 검사. missing row 새 계약 구현/수용은 아님 |
| [PostgreSQL test](https://github.com/refinvest-dev/trading-review-api/blob/d686063c86cade9404194b4c95fd997b8f461a20/internal/platform/identity/snowflake_postgres_test.go) | 일부 정상 test는 최초 auto INSERT에 의존. missing table과 missing row가 다르며 deferred FK commit 시험도 UPDATE 이후 실패로 재설계 필요 |
| [Account 조립](https://github.com/refinvest-dev/trading-review-api/blob/d686063c86cade9404194b4c95fd997b8f461a20/internal/modules/tradingrecord/internal/composition/account.go)·[Book 조립](https://github.com/refinvest-dev/trading-review-api/blob/d686063c86cade9404194b4c95fd997b8f461a20/internal/modules/tradingrecord/internal/composition/book.go) | NextID 함수 주입, callback 오류가 Application에서 반환되는 경계 존재. safe operation 오류 translation을 다음 구현에 포함해야 함 |
| [Import 조립](https://github.com/refinvest-dev/trading-review-api/blob/d686063c86cade9404194b4c95fd997b8f461a20/internal/modules/tradingrecord/internal/composition/importing.go)·[recovery](https://github.com/refinvest-dev/trading-review-api/blob/d686063c86cade9404194b4c95fd997b8f461a20/internal/modules/tradingrecord/internal/application/importing/recovery.go) | ID/provider 준비의 실패와 업무 commit UNKNOWN 구분, 원 fence replay-only 보존 |

[ADR-0002 T04](../docs/adr/0002-durable-snowflake-allocation.md#t04-후속-source-확인-초기화-gate와-현재-구현)·
[기존 T04/T05 자료](../docs/design/account-book-storage/identity-and-values.md)·[runtime G02](../docs/design/import-pin-runtime-integration.md)를 대조했다.
bit/epoch·기존 ID·UUID·wire/hash/Domain typed ID는 유지하므로 제품 정본/consumer wire 변경은 수행하지 않았다.

## 재검토에서 확정한 경계

- missing node row는 기존 ErrState이며 missing table/DB 장애와 구분. UNKNOWN/cleanup 우선·ID=0 유지, 새 public enum 없음.
- constructor/startup 존재 검사만으로 충분하지 않으며 실제 Next의 잠금 조회에서 부재를 거절.
- 초기화/seed는 별도 권한의 insert-only 설치, 기존 row 자동 덮어쓰기/성공 처리 없음. 실제 도구/운영 SQL은 후속.
- (-1,0)은 검증된 신규 설치의 표현이며 권위 증거가 아님. 유효 과거 값으로 reset/restore를 현재 row만으로 검출한다는 주장 금지.
- allocator 불확실성을 아직 시작하지 않은 업무 Tx의 OutcomeUnknown으로 확대하지 않음. 원 key/receipt/Gap 불변식 유지.
- 기존 commit test를 missing row 조기 실패로 대체하지 않고 UPDATE 뒤 실제 commit 실패 경계를 검증하도록 계획.

## 검사와 미실행

선행 PR/branch/status·고정 source와 문서를 읽기 전용으로 대조했다.
변경 Markdown 12개, 전체 Markdown 302개·상대 링크 2,302개, 변경 링크 508개·anchor 11개·고정 source 경로 12개를 검사했다.
fence·공백·허용 변경 범위와 사용자/환경 파일 20개의 hash·다른 저장소 상태를 보존했다.
PR head CI는 해당 PR의 실제 결과를 따르며 로컬 ignored 문서 검사 기록과 구분한다.
Next/constructor·Application·test fixture·SQL/DDL·env·권한·CI를 수정하지 않았다.
SFL-A01~08·새 PostgreSQL/commit/network/운영 seed·restore/부하·HTTP/E2E는 이번에 실행하지 않았다.
기존 CI 성공은 기존 구현 회귀이며 새 missing-state 계약의 코드 수용 증거가 아니다.
