# Book 삭제 접수의 Go 구현 경계

제품 정책은 [Context ADR-094](https://github.com/refinvest-dev/context/blob/faf0b2dd93c3bec46f6e939c6ef94e6f4354e7dc/docs/TRADING_REVIEW_DELETE_BOOK_POLICY.md)다.
고정 commit의 결정은 Book DELETE 하나에 적용한다. 여기서는 기존 Go 코드에 연결할 경로와 검증 순서를 정의한다.

## 요청 처리와 소유권

| 경계 | 구현할 책임 |
|---|---|
| Core 중계와 Go HTTP | 기존 Book DELETE path와 단일 `Idempotency-Key`를 typed Book ID·command로 변환한다. Book 삭제 전용 위임으로 actor와 현재 권위 revision을 확인한다. |
| Workflow | 접수 Tx를 시작한다. 같은 Scope의 Record·Analysis 능력을 조율하고 commit 성공 뒤 결과를 반환한다. 같은 키로 복구할 때도 각 호출의 현재 Member 잠금을 확인한다. |
| TradingRecord | 검증된 Book/Account 관계, 상태와 삭제 차단, 기존 키·Request, 원 count/closure와 checklist를 판단·보존한다. |
| Analysis | 해당 Book의 영향을 받는 논리 Run·결과와 정리 작업을 자기 저장소에서 찾고 차단·정리 의도를 같은 Tx에 저장한다. |

새 요청에는 `TRADING_BOOK / BOOK_SUBTREE`를 고정한다. Account·Book은 각각 ACTIVE 또는 ARCHIVED일 수 있다.
[기존 PostgreSQL Scope Guard](../../../internal/modules/tradingrecord/internal/adapter/outbound/postgres/bookscope/locks.go)로
owner를 제한하고 Account→Book을 잠근 뒤 현재 Tombstone과 관계를 다시 확인한다.
Import 및 CreateBook의 ACTIVE-only 판정을 삭제 접수로 재사용할 수 없다.

원 namespace를 잠근 뒤 정상 완료 매핑이 있으면 Record의 request 조회로 분기한다. Root 제거 뒤에도
보관 요청의 owner·target type·target ID·scope와 원 fingerprint가 일치하면 같은 ID를 현재 상태로 반환한다.
이 분기는 Book Root의 활성 상태·새 ID·Analysis 정리 intent를 요구하지 않는다. 새 키, 변경 대상,
손상 매핑의 오류 우선순위는 ADR-094의 판정을 따른다.

## 구현된 TradingRecord 참여 범위

[Book 삭제 계약](../../../internal/modules/tradingrecord/contract/bookdelete/resolve.go)을 기존
[모듈 조립](../../../internal/modules/tradingrecord/book_deletion.go)에서 실제 READ COMMITTED Tx에 결속했다.

- `Replay`는 owner와 `deleteTradingBook` namespace의 기존 매핑을 잠근다. 동일 Book의 저장된 요청과
  체크포인트를 한 문장에서 읽어 원 counts와 `LEGACY_PARTIAL`을 보존한다. 이미 제거된 Book/Account를 조인하지 않는다.
  불완전하거나 다른 request에 연결된 매핑은 정합성 오류, 다른 Book에 사용된 정상 키는 충돌이다.
- `LockTarget`은 owner로 제한해 Account→Book을 잠그고 현재 상태·세대·tombstone을 확인한다. ACTIVE와 ARCHIVED의
  네 조합을 허용한다. 같은 Tx에서 이후 저장 단계가 사용할 Account/Book ID와 현재 Book 세대를 반환한다.

호출하는 Workflow가 Book 삭제 전용 Member 권위를 검증하고 잠금을 먼저 잡아야 한다. `Replay`의 miss는 새 키의
선점이나 rollback 확인과 별개다. 신규 분기의 고유 키 선점과 경합 후 승자 재조회는 Workflow 접수 Tx에 연결한다.
이 참여 기능은 요청 생성, 카운트 집계, tombstone·매핑 쓰기, HTTP 응답을 실행하지 않는다.

[PostgreSQL 검증](../../../internal/modules/tradingrecord/tests/integration/bookdeletion/admission_test.go)은 Core 저장 형식의
격리 fixture에서 원 hash/ID의 replay, Root 제거 뒤 현재 상태·체크포인트, ARCHIVED, foreign·retained tombstone,
손상 매핑과 Tx 누락을 검증한다. [실제 잠금 경합](../../../internal/modules/tradingrecord/tests/integration/bookdeletion/guard_test.go)은
삭제 표식의 커밋과 롤백을 각각 재현한다.

## PostgreSQL 검증 순서

1. Core가 실제로 생성한 기존 `deleteTradingBook` 매핑과 request를 보존한 fixture에서 시작한다.
   ACTIVE/ARCHIVED 네 조합, 다른 owner, retained tombstone, Root가 사라진 replay, 고정 `LEGACY_PARTIAL`을 확인한다.
2. Authoritative Member·namespace·Account→Book과 영향 범위에 필요한 control fence를 같은 Tx에서 확인한다.
   같은 키의 동시 호출, 다른 키의 삭제 경합, Member 차단과 접수의 두 커밋 순서에서 관측 결과를 비교한다.
3. Import/발행·삭제가 선행하는 두 순서를 각각 실제 DB에서 재현한다. Request-time count와 영향 범위를
   검증하고 Analysis 쓰기 실패 시 generation·tombstone·request·양 모듈의 영향 기록과 mapping이 모두 rollback되는지 확인한다.
   [기존 Scope Guard 테스트](../../../engineering/BOOK_DELETION_SCOPE_VERIFICATION.md)의 row/tombstone 경합은 이 검증의 일부다.
4. 실제 COMMIT 응답 유실 뒤 같은 키로 최대 한 요청과 한 세대가 남는지 확인한다.
   정상 replay와 최종 결과 확인 불가를 구분한다. DB 밖에서는 접수 이후 Worker 재개·상태 GET 호환·Core fallback 차단을 별도로 검증한다.

공개·내부 OpenAPI 및 Member authority의 정확한 프로파일은 [Context #100](https://github.com/refinvest-dev/context/pull/100)에
반영됐다. 남은 구현은 실제 Book 삭제 권위 결속, 신규 키 선점, Record/Analysis inventory와 접수 원자 저장이다.
전환은 기존 Core의 read-only status GET 호환 또는 함께 전환할 status 경로와 Go Worker의 실제 처리 증거가 준비된 뒤 진행한다.
