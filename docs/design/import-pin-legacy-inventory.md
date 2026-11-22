# Import pin legacy inventory와 읽기 호환 범위

상태: **로컬 사전 집계 수행, 실제 이관 target·행별 proof/decoder 미확정**.
[검토 기록](../../engineering/import-pin-readiness/README.md), [원 출처/legacy 판별](import-pin-physical-storage.md#legacy와-출처-부재-판별),
[DB 인계 계획](../../engineering/DATABASE_HANDOVER.md)을 함께 읽는다. legacy 읽기와 신규 지원 승인은 서로 다른 경로다.

## 이번 관측으로 확정하지 않는 것

현재 로컬 Core 설정 후보에는 조사한 필수 TR 관계가 없었다. integration public에는 fixture Session/원 생성 mapping 각각 111개가 있었다.
다른 test schema의 같은 이름 관계도 관측했으나 이를 자동 target 선택에 사용하지 않았다.
이는 운영 데이터가 없다는 결론이나 신규 설치 승인·호환 decoder 설치 증거가 아니다. 실제 target과 이관할 데이터의 존재를 먼저 확인한다.
실제 legacy가 없으면 신규 설치 경로로 분리하고, 필요 없는 역사 proof를 fixture에서 만들어 설치하지 않는다.

## 조사 단계

| 단계 | 할 일 | 결과의 의미 |
|---|---|---|
| A. target/schema 사전 확인 | 명시 target·schema·encoding/권한, 관계/column/type/제약/history source를 확인 | 이번 SQL은 관련 public catalog와 전체 schema의 필수 관계 수만 관측. 실제 target/전체 DDL 일치 증명은 아님 |
| B. bounded 집계 | raw pin byte 범위·JSON 형태/중복/예산, 정책 tuple 수·부모/owner·create mapping 관계 | 이번 로컬 집계까지 수행. 행별 producer/identity·decoder 지원 증거가 아님 |
| C. 보호된 행별 inventory | 실제 target의 원 Session/owner/parent/policy/raw pin/key/mapping과 producer·원 request witness를 같은 안정된 snapshot에 결속 | 미실행. 값을 Git/PR/일반 로그로 내보내지 않음 |
| D. reader 수용·proof 설치 | 입증한 producer/codec에 따른 정상/미지원/손상·현재 Guard/원 replay·rollback/복원을 검증 | 미실행. runtime lazy 생성·current/default/hash 추측으로 대체하지 않음 |

[preflight.sql](../../engineering/import-pin-readiness/preflight.sql)과 [profile-survey.sql](../../engineering/import-pin-readiness/profile-survey.sql)은 PostgreSQL 16+의 **public 후보 조사 SQL**이다.
다른 schema는 명시 검토 후 identifier를 바꾸며 search_path나 이름 검색으로 자동 선택하지 않는다.
실행 연결은 operator가 보호된 설정에서 지정한다. SQL 파일에 접속정보를 쓰지 않는다. script마다 READ ONLY/REPEATABLE READ·8s statement/1s lock·15s idle 한도와 ROLLBACK을 사용한다.
관계/필수 column/type를 검토한 뒤 B를 실행한다. 부재/권한/timeout/표현 오류는 실패 또는 미실행이지 0건 호환 성공이 아니다.
A/B는 독립 transaction이다. 이번 두 DB도 서로 다른 snapshot이다. 행별 proof를 만들 C에서는 catalog/원 값/binding과 writer cutover 조건을 함께 고정해야 한다.

## 집계의 한계와 형식 분류

32 KiB는 이번 SQL의 **parse 조사 예산**이다. 기존 row의 허용/보관/읽기 상한이나 새 decoder 규칙을 소급 확정하지 않는다.
초과 row는 raw pin 전체를 parse하지 않고 별도 count로 남긴다. 자동 truncate·새 hash 계산·손상 판정하지 않는다.
SQL의 jsonb 변환은 bounded shape 집계용이며 원 TEXT를 UPDATE하거나 identity를 재직렬화하는 도구가 아니다.
[PostgreSQL JSON 검사](https://www.postgresql.org/docs/16/functions-json.html)와
[입력 표현 검사](https://www.postgresql.org/docs/16/functions-info.html)를 조합해, JSONB로 표현할 수 없는 객체를 중복 key와 별도로 분류한다.
합성 NUL escape 객체 때문에 초기 집계의 duplicate count가 잘못 증가하는 것을 발견해 수정/재검증했다.
이 SQL 통과만으로 Go strict codec·Domain 불변식·정본 hash/projection이 확인되는 것은 아니다.

## 행별 proof에 필요한 최소 근거

아래는 보호된 조사물의 필드 범위다. 새 public DTO/DB proof schema를 활성화한 것이 아니다.

| 범주 | 확인·보존할 값 |
|---|---|
| 환경/수명 | 내부 target 식별·schema/history evidence, snapshot/cutover 시점·Core TR writer 중단 조건·재검토/복원 범위 |
| producer/reader | 실제 생성 source/형식과 이를 입증한 근거, 명시 reader profile·지원/미지원 범위. 시간·ID 모양만으로 producer 선택 금지 |
| 원 row | 원 Session ID·owner·Book/Account 연결·정책 5개·원 pin bytes/encoding·status/version/generation·원 native 표시/Origin 상태 |
| 원 request/멱등성 | 기존 operation/key·원 fingerprint·resource ID·owner 결속, 명시 request witness 또는 부재/미확인 표시 |
| 정합성/보호 | 해당 행의 원 값과 근거의 exact binding·무변경 증거, 보호된 접근/보관/폐기·review 결과 |

Session 원 값·key/fingerprint/hash도 식별 가능성이 있는 데이터다. 공유 문서에는 건수/미확인 범위만 남긴다.
필요한 원 값은 기존 lifecycle/권한을 따르는 보호된 조사물에서 취급하며 새로운 암호화/서명 scheme을 이 문서로 도입하지 않는다.
설치 직전 원 row/key/binding이 조사 snapshot과 일치하는지 재검증한다. 바뀌었거나 writer 중단이 입증되지 않으면 자동 proof 설치/접근 개방하지 않는다.

## source에서 주의할 차이

[Core Create](https://github.com/refinvest-dev/core-api/blob/6ff004abb48bb33f8ad9b4122b9542f7285e1e7e/tradingreview/application/src/main/kotlin/com/refinvest/core/tradingreview/application/importsession/create/CreateTradingImportSessionService.kt)는
원 fingerprint에 clientRequestReference를 포함하지만, [V2 Session schema](https://github.com/refinvest-dev/core-api/blob/6ff004abb48bb33f8ad9b4122b9542f7285e1e7e/tradingreview/adapter/persistence/src/main/resources/db/migration/V2__trading_import_artifacts.sql)는 그 request witness column을 정의하지 않는다.
따라서 Session과 fingerprint만으로 원 request 전체를 복원할 수 있다고 가정하지 않는다. 원 witness/기존 replay profile의 가용성을 실제 inventory에서 확인한다.
[Core configured pin](https://github.com/refinvest-dev/core-api/blob/6ff004abb48bb33f8ad9b4122b9542f7285e1e7e/app/src/main/kotlin/com/refinvest/core/config/TradingVersionConfiguration.kt)은 구조/문자열 검사를 거쳐 재직렬화한다.
설정 원문을 과거 저장 bytes나 canonical component hash 승인 근거로 삼지 않는다.
[실행 terms 설정](https://github.com/refinvest-dev/core-api/blob/6ff004abb48bb33f8ad9b4122b9542f7285e1e7e/app/src/main/kotlin/com/refinvest/core/config/TradingNormalizationConfiguration.kt)과
[V3 Run 저장](https://github.com/refinvest-dev/core-api/blob/6ff004abb48bb33f8ad9b4122b9542f7285e1e7e/tradingreview/adapter/persistence/src/main/resources/db/migration/V3__trading_normalization_dispatch.sql)은 후속 실행 입력이며 Create 당시 승인 출처를 대신하지 않는다.

같은 key·원 mapping/fingerprint/raw JSON/ID는 보존한다. 여러 hash 규칙을 시도해 맞는 decoder를 고르거나 새 ADR-085 값을 default/backfill하지 않는다.
Source 형식 미지원·입증한 형식의 손상·정상 retired receipt·현재 실행 지원 종료를 구분하고 기존 public 오류를 유지한다.
실제 migration authority/history·full Restore·권위/삭제 Guard·기존 ID·backup 수용과 함께 검증한 뒤에만 legacy reader를 연결한다.
