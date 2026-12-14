# Account 삭제 접수와 하위 Book 정리 설계

제품 의미는 [Context ADR-096](https://github.com/refinvest-dev/context/blob/2da8035029dd9cc6b79398e87f63c0755e9dc25e/docs/TRADING_REVIEW_DELETE_ACCOUNT_POLICY.md)을 따른다.
[Book 삭제의 서비스 E2E](https://github.com/refinvest-dev/integration/pull/84)는 제어 규약을 마련하기 전의 독립
Book 경로를 검증했다. 아래는 새 Account 경로의 저장·실행 설계와 PostgreSQL 수용 기준이다.

## 현재 코드에서 연결할 경계

| 현재 경로 | Account 삭제에 필요한 변경 |
|---|---|
| [Go Book 실행 Guard](../../../internal/modules/tradingrecord/internal/adapter/outbound/postgres/bookdeletion/account_control.go) | Account가 차단돼도 해당 Account의 원 요청에 정확히 연결된 독립 Book은 자기 lease로 계속 진행한다. |
| [Go Book 완료와 보존 증거](../../../internal/modules/tradingrecord/internal/adapter/outbound/postgres/bookdeletion/complete.go) | 물리 Book 제거 이후 공유 Account 제어 행과 원 요청·tombstone·lease를 확인하고 정리를 계속한다. |
| [Go Book의 원 Account 관계](../../../engineering/BOOK_DELETION_PARENT_VERIFICATION.md) | 접수에서 관계를 고정하고 Book 행 제거 뒤에도 원 요청과 비교한다. |
| [공유 Account 제어 행](../../../engineering/ACCOUNT_DELETION_CONTROL_VERIFICATION.md) | 현재 Go 쓰기와 Book 삭제 실행이 같은 PostgreSQL 행을 잠근다. |
| [Go Account 내부 접수](../../../engineering/ACCOUNT_DELETION_ADMISSION_VERIFICATION.md) | 접근 차단·요청 시점 count·정리 범위·독립 Book 의존성을 같은 Tx에서 저장한다. Account HTTP는 후속이다. |
| [Go Account Worker](../../../engineering/ACCOUNT_DELETION_WORKER_PLANNING.md) | 원 요청 선점·취소 단계 진입·bounded Book 계획·정상 대기와 기한 초과를 처리한다. |
| [독립 Book 의존성 검증](../../../engineering/ACCOUNT_DELETION_BOOK_DEPENDENCY_VERIFICATION.md) | 원 Book의 완료 증거와 현재 DB 부재를 대조해 해당 receipt에 검증 기록을 남긴다. |
| [내부 Book Normalization 정리](../../../engineering/ACCOUNT_DELETION_INTERNAL_NORMALIZATION_VERIFICATION.md) | 원 Account 요청으로 하나의 Run을 정리하고 확정된 부재를 기록한다. |
| [Account 임시 사본 정리와 체크포인트](../../../engineering/ACCOUNT_DELETION_TEMPORARY_COPIES_VERIFICATION.md) | 내부 Book 사본과 공유 spool의 실제 부재를 확인한다. 독립 Book의 원 검증 기록과 함께 Account `TEMPORARY_COPIES`를 확정한다. |
| [Account Compute 부재 체크포인트](../../../engineering/ACCOUNT_DELETION_COMPUTE_RUNTIME_VERIFICATION.md) | 캡처한 Session·Run·attempt·dispatch와 Run별 부재를 대조한다. 독립 Book 원 검증 기록·현재 component를 함께 확인해 Account `COMPUTE_RUNTIME`를 기록한다. |
| [Account primary purge 진입](../../../engineering/ACCOUNT_DELETION_PRIMARY_PURGE_ENTRY.md) | 두 체크포인트와 현재 근거를 같은 Tx에서 확인하고 기존 lease로 `PURGING_PRIMARY`를 시작한다. |
| [내부 Book DB 정리](../../../engineering/ACCOUNT_DELETION_INTERNAL_BOOK_PRIMARY_DATA.md) | 원 Account 요청에 포함된 Book DB 행을 제거하고 Book별 부재와 Revision 관계를 보존한다. Object·키·파생 결과가 남아 있으면 Account 행을 유지한다. |
| [내부 Book 원본·키 접근 정리](../../../engineering/ACCOUNT_DELETION_INTERNAL_RAW_STORAGE.md) | 내부 Book의 원본 부재와 로컬 DEK 접근 부재를 검증해 Account `RAW_OBJECTS`·`RAW_KEYS`를 기록한다. |
| [내부 Book 파생 결과 정리 검증](../../../engineering/ACCOUNT_DELETION_DERIVED_RESULTS.md) | 내부 Book의 캡처·Compute·사본·DB 증거와 Analysis의 빈 Account scope를 대조해 `DERIVED_RESULTS`를 기록한다. |
| [Account PRIMARY_DATA 확정](../../../engineering/ACCOUNT_DELETION_PRIMARY_DATA.md) | 내부 Book과 원 독립 Book의 근거를 다시 확인하고, Account 행 제거와 부재 기록을 같은 Tx에서 처리한다. |
| [Account 완료 판정](../../../engineering/ACCOUNT_DELETION_COMPLETION.md) | 보존된 원 요청에서 `PURGING_OBJECTS`로 진입하고, 원 체크리스트와 현재 부재를 대조해 `COMPLETED`를 확정한다. |
| [Account Worker 실행](../../../engineering/ACCOUNT_DELETION_WORKER_RUNTIME.md) | 명시 모드에서 기존 Account 요청을 자동 선점하고 저장된 단계부터 이어서 처리한다. |
| [Account DELETE 격리 HTTP](../../../engineering/ACCOUNT_DELETION_HTTP_VERIFICATION.md) | 전용 위임, 같은 Tx의 Member·Account 확인과 같은 키 복구를 실제 TLS·PostgreSQL fixture에서 검증한다. |
| [Core Account 접수](https://github.com/refinvest-dev/core-api/blob/17f18d23c6d698e6fb773274deecdb8000e13107/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/account/delete/DeleteTradingAccountService.kt) | 기존 operation·hash·상태 허용을 유지한다. 정리 작업의 누락을 피하려면 Go 접수 시 count와 복원 가능한 하위 범위를 함께 고정한다. |
| [Core 자식 검색](https://github.com/refinvest-dev/core-api/blob/17f18d23c6d698e6fb773274deecdb8000e13107/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/DeletionScopeRows.kt#L22) | Session 작업 행 경유의 검색만으로는 Session 0개 또는 Account 관계를 잃은 Book의 정리 의무를 보장할 수 없다. |

## 제어 권한과 잠금 순서

물리 제어 기준은 [T02의 공유 Account control row 우선안](../account-book-storage/control-and-overlap.md#t02-공통-control-anchor-우선안)을 우선 검증한다.
Account 행과 별개로 필요한 정리 수명 동안 `owner + AccountID`의 같은 잠금 대상을 사용할 수 있어야 한다.
Book 삭제에 불변 owner·Account·Book·원 요청 및 Book generation 관계를 남긴다.
Root 소멸 뒤에도 조회할 수 있는 관계와 두 작업이 같은 잠금을 사용하는지는 각각 검증한다.

새 Account와 해당 제어 행은 같은 Tx에서 생성한다. 기존 대상은 승인된 backfill·검증을 거친다.
관계가 확인된 legacy 대상만 제어 경로에 넣는다. 런타임에서 요청 DTO 값이나 추정한 ID로 빈 제어 행을 만들지 않는다.
미확인 legacy 범위는 원 소유자의 접근 차단과 복구 기록을 유지하되 실제 부재가 확인될 때까지 완료를 막는다.

1. public 접수는 Member 권위와 멱등 namespace를 확인한 뒤 공유 제어 기준을 먼저 잠근다.
   이후 Account→Book→하위 자원 순서를 사용하며, 관련 요청과 증거 행은 안정된 순서로 처리한다.
2. Worker의 선점 Tx는 lease만 정한다. 다음 계획·결과 확인·완료 Tx에서 공유 제어 기준과 현재
   lease/version을 확인한다. 해당 단계가 필요한 살아 있는 행은 같은 순서로 잠근다.
3. Compute·Storage 호출은 Tx 밖에서 수행한다. 돌아온 결과는 새 Tx에서 원 request·scope·incarnation·
   generation·lease와 현재 상태를 다시 검증한다. Account 차단이 들어와도 이미 구성한 독립 Book의
   계획은 유효한 제어 관계 아래 그대로 사용한다. 원 관계나 lease가 달라졌으면 결과를 저장하지 않는다.

모든 관련 writer가 같은 계정 제어 기준과 Guard를 따르기 전에는 새 Account 삭제를 활성화할 수 없다.
Account/Book row, 멱등 처리, FK/trigger, 발행·grant·작업 접수 및 retained 완료의 실제 SQL 순서와
READ COMMITTED 아래 실제 내부 Account 접수와 Book 접수의 두 커밋 순서를 PostgreSQL에서 검증한다.

## 접수와 실행의 포트

| 소비자 | 책임 |
|---|---|
| Workflow Account 접수 | 같은 Tx에 TradingRecord와 Analysis를 참여시킨다. 원 mapping·snapshot·정리 의도·범위와 차단이 함께 commit된 receipt를 반환한다. |
| TradingRecord 접수 | owner의 Account를 제어 기준 아래 로드하고 멱등 매핑·원 상태를 검증한다. 새 generation·tombstone·원 request와 관계, 하위 Record 및 재처리 범위를 보관한다. |
| Analysis 접수·정리 | 같은 Tx에서 해당 Account·Book의 inventory와 cleanup intent를 확정한다. 후속 부재 증거는 Analysis가 제공한다. |
| 독립 Book Worker | 원 Book 요청과 현재 Book lease를 확인하고 기존 단계에 맞춰 작업한다. Account receipt의 ID나 lease를 사용하지 않는다. |
| Account Worker | 독립 Book 요청이 없는 Book은 원 Account 계획의 내부 정리 항목으로 소비한다. Account 작업과 Book 범위의 참조를 검증해 기존 증거 확인 절차를 재사용한다. 외부에 Book DELETE 요청을 생성하지 않는다. |
| Account primary purge | 하위 Book의 전체 부재 증거와 Account 아래 DB 자료를 대조한다. 내부 Book의 DB·파생 결과·원본·키 접근 부재가 모두 확인되면 Account 행의 제거·부재 확인과 `PRIMARY_DATA`를 한 Tx에서 저장한다. |
| 최종 판정 | 새 Tx에서 같은 제어 권한으로 Account 행 부재, 모듈별 범위 증거와 전체 체크리스트를 다시 확인해 `COMPLETED`와 lease 반환을 저장한다. |

공개 요청의 reader와 변경이 필요한 Store를 구분한다. 서로 다른 키의 요청을 병합하거나 일반 `Update`를
통해 접수·완료를 우회하는 쓰기 능력을 만들지 않는다. 기존 Book worker의 lease 계약은 `TRADING_BOOK`
원 요청에 묶여 있으므로 내부 항목에 같은 타입을 바로 대입할 수 없다. 기존 확인 로직의 재사용 범위를
실제 Store·Workflow에서 좁혀 결정한다.

## 검증 순서

1. **Book 관계와 제어 기반** — 새 Book 삭제의 불변 parent 관계, Session 0개 및 Book 행 제거 후 관계,
   stale lease·누락 관계·owner 불일치 거절을 먼저 검증한다.
2. **Account 접수·차단** — 기존 응답 복구, 두 요청이 각자 먼저 commit되는 경우, 저장 실패 rollback,
   Count/정리 범위의 차이, Analysis·재처리 목록의 실제 범위 검증을 수행한다.
3. **실행 및 완료** — Book 내부 항목과 독립 Book 요청, 뒤늦은 Object/Compute 효과, terminal 실패와
   remediation을 검증한다. Account 행과 `PRIMARY_DATA` 저장의 원자성, 행 제거 후 재시작,
   미확인 component의 완료 보류를 시험한다.

증거 공유를 간단한 `COMPLETED` 상태 확인으로 구현하지 않는다. Analysis·재처리 데이터가 있는 Book과
외부 Object/키 저장소는 해당 부재 증거가 준비된 뒤 완료 범위에 포함한다. 이 설계 검토에서는 새 SQL·동시성·
서비스 E2E를 실행하지 않았다. 운영에서는 Core Trading Review writer 중단과 DB·파일 인계를 먼저 확인한다.
