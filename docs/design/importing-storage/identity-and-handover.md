# Import row·ID·값·DB 인계 검토

상태: [저장 설계](README.md)의 source/정본 대조와 적용 전 gate다. 실제 schema/history·사용자 DB를 조사/수정한 기록이 아니다.
기존 PostgreSQL에서 **Trading Review 관련 테이블/Artifact만** Go가 인계한다. Member/Strategy/Backtest/Compute 소유권을 옮기지 않는다.
Core TR 업무/Worker는 중단하고 Go가 단일 쓰기 주체다. 동시 두 업무 writer 운영을 요구하지 않는다.
Core 브라우저 인증/중계의 존속과 기존 TR writer 비활성화를 구분한다.

## 현재 저장 묶음과 권위

| 묶음 | Core source 기준 migration/표현 | Go 검토 |
|---|---|---|
| Session/Artifact | V2 bigint ID·policy/version text·두 role unique·raw key/DEK·timestamp/version, V3 이후 status/head 추가 | Root/두 Entity의 변경 권위·typed row→Restore, 일반 Store 변경 범위 |
| Run/Attempt/Dispatch | V3 UUID·active Session/Run partial unique·attempt token/lease·입력 JSONB | 기존 UUID/opaque job/key 보존, current binding/전용 writer |
| input/delivery pin | V4 input_identity_json·V6 result_delivery_policy_json은 legacy nullable | 조회/복원 호환성과 신규/재실행 admission을 분리. current/default 보정 금지 |
| stage/publication/ACK | V5~V8 stage items·Revision/membership/근거·ACK·UTF-16 sort key·supplement | private stage/immutable public data·원자 visibility·Outbox 구분 |
| result version pair | V9 pair backfill/불변 trigger·Run/Dispatch FK·Revision 성공 유일성 | 기존 검증/backfill 이력과 발급 key/hash 보존, migration 재실행 금지 |
| runtime 전환/삭제/retention | V10 cutover·V13~V17 checkpoint/lease·retry/clock·count snapshot | 현재 작업/cleanup·control 포함 인계. 파일 존재만으로 적용/완료 판단 금지 |

이는 전체 DB 최종 schema 목록이나 migration 실행 순서 확정표가 아니다. 선행/다른 feature의 V11/V12·V18 이후 번호도
전체 history에서 확인한다. module별 migrations 디렉터리와 서비스 전체 migration authority/실행 순서는 다른 문제다.
Core Flyway/일반 integration filename 장부·실제 catalog를 혼동하지 않는다.

## ID·참조·중복 경계

새 Aggregate ID는 Snowflake이고 Application의 생성 능력을 통해 명시 주입한다.
기존 Session/Artifact bigint·NormalizationRun/Dispatch/Attempt/Revision UUID·FK·logical key·Compute opaque ID는
신규 Root 정책만으로 변환/재발급하지 않는다. 새 leaf ID package는 실제 cycle이 있을 때만 도입한다.
port 이름의 ByID는 소유 ID를 의미하며 SessionID와 ArtifactID를 cast/float64/JSON number 경유로 섞지 않는다.
legacy ID 보존·Snowflake node/seed·재기동/restore·다른 publisher의 authority는 별도 운영 검증이다.

source public mapping resource_id는 bigint다. Import command별 Session/Artifact/Deletion 참조 종류를 operation과 함께 해석한다.
미완료 NULL을 0으로 읽거나 새 범용 ResourceID/string table로 무조건 갈아타지 않는다.
새 logical identity와 transport mapping·원 policy resolve를 구분하며 결과 쌍까지 포함하는 성공 유일성을 보존한다.

## 값과 시각

| 값 | 저장/복원 규칙 |
|---|---|
| JSON/JSONB pin | typed 의미/숫자·필수/nullable를 검증. jsonb::text/DB collation은 canonical bytes 아님 |
| input/manifest/result/ACK hash | 정본의 정확한 version·byte/semantic 규칙을 구분. 재직렬화·최신 registry로 임의 갱신 금지 |
| 신규 metadata 시간 | Core 비교/정밀도·UTC와 approved round/overflow 규칙을 필드별 검토. 저장 왕복/동일성 별도 증거 |
| source/hash 시각 | 원 precision/timezone·canonical 표현을 보존. metadata truncate/round helper 일괄 적용 금지 |
| Run/Attempt 시각 | Run started_at null과 admission 때 기록되는 Attempt.started_at의 현재 차이를 보존/리뷰. 실행 elapsed time으로 무조건 사용 금지 |
| lease/TTL/cleanup | 잠금 뒤 fresh 기준·expiry equality·영속 deadline/정책과 attempt counters를 구분. 재시작/replay로 연장 금지 |
| policy/version/zone/이름 | 공개 schema 허용과 실제 column 길이·Core UTF-16·Go scalar/byte 단위를 대조. 잘라내기/trim/NFC로 보정 금지 |
| optional/빈 결과 | absent/null/0/false와 legacy 미계산·검증된 0을 구분. Query 빈 items는 []·quality 누락은 정상 빈 report 아님 |

공개 VersionIdentifier의 200과 기존 일부 policy/version column VARCHAR(100), timezone column 제한 등은
동일 범위가 아니다. 지원 registry/입력 정책·실제 인계 catalog와 schema 변경 필요성을 함께 확인한다.
한도를 넘는 값을 DB에 넣고 발생한 오류를 잘라내거나 사용자 400으로 일괄 바꾸지 않는다.
rawDescriptor/DEK/key_version·filename의 NULL 제약과 실제 Object/key 부재는 다른 증거다.

V16 terminal anchor backfill은 검증 가능한 기존 publication/failure 전이 시각만 사용한다.
acceptedAt+7d·rejectedAt+24h와 초기/운영 실패 uploadedAt+24h의 정본 clock을 구분하며
legacy unknown anchor·이미 만료된 raw를 현재 시각으로 살리지 않는다. 재시도는 원 deadline을 임의 연장하지 않는다.

## 적용 전 인계 자료

1. 실제 대상/권한·TR 설치 유무·schema/history/checksum/backup·복구를 확인한다. 로컬 Core 후보·격리 integration을 실제 인계 DB로 대체하지 않는다.
2. owner/parent chain·role/active head·Run/Dispatch/attempt·정확 input/version/result pair·실제 Object/DEK/권한과
   orphan/unknown/expired row·stage/ACK/control/checkpoint를 분류한다. row count만으로 identity/정합성 보존을 주장하지 않는다.
3. Core TR ingress/admission/Worker 중단·미확정 외부 create·진행 중 lease/ACK/cleanup의 처리/복구 순서를 확정한다.
   stopped process/lease expiry만으로 Compute job·이미 발급 grant·독립 copy가 사라졌다고 하지 않는다.
4. 새 migration authority·ID/node/seed·읽기/쓰기 권한·물리 table/FK/index·rollback·정본 snapshot pin과 운영 관측을 확인한다.
   미기록 migration 자동 실행·baseline/repair·기존 key/hash 재작성·데이터 초기화는 하지 않는다.
5. 격리 리허설에서 실제 source/정본의 수용 조건을 검증한 뒤 명시 범위의 구현/배포로 전환한다.
   authority profile/쓰기 선형화·IC-P01~P06 미채택과 actual Go business HTTP/Worker 부재는 별도 gate다.

근거: [V2](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/resources/db/migration/V2__trading_import_artifacts.sql)·[V3](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/resources/db/migration/V3__trading_normalization_dispatch.sql)·[V4](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/resources/db/migration/V4__trading_normalization_input_identity.sql)·[V6](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/resources/db/migration/V6__trading_result_delivery_policy.sql)·[V9](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/resources/db/migration/V9__trading_normalization_result_pin.sql)·[V16](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/resources/db/migration/V16__trading_raw_policy_clocks.sql)·[V17](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/resources/db/migration/V17__trading_deletion_count_snapshot.sql),
[Run mapper](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/NormalizationRunPersistenceMapper.kt)·[Admission rows](https://github.com/refinvest-dev/core-api/blob/c5dc6dec95eadc02f6e407b0e70fcee2c583c336/tradingreview/adapter/persistence/src/main/kotlin/com/refinvest/core/tradingreview/adapter/persistence/NormalizationAdmissionRows.kt),
[전체 Core inventory](../../../engineering/CORE_PERSISTENCE_INVENTORY.md)·[DB 인계](../../../engineering/DATABASE_HANDOVER.md).
