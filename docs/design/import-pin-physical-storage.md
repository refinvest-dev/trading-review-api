# Import pin 출처의 물리 저장·Tx 설계

상태: ADR-085의 [논리 계약](import-pin-provenance-storage.md)을 구체화한 **Go 기술 우선안**이다. 후속 [Origin SQL 실험](../../engineering/IMPORT_PIN_ORIGIN_SQL_VERIFICATION.md)에서 일부 관계/원자성/경합을 test-only PostgreSQL fixture로 검증했다. 이후 Store를 구현했고, 표·열·FK는 [tradingrecord 0013](../../migrations/tradingrecord/0013_import_pin_origins.sql)이 만든다(2027-01-02, 적용한 환경 없음). legacy proof 관계는 만들지 않았다.
제품 의미는 [Context Versioning §2.2](https://github.com/refinvest-dev/context/blob/61f29035bbb1547af0be4a6d98a1f99f600d4828/docs/TRADING_VERSIONING.md#22-신규-import-normalization-pin-hash-규칙)가 정본이다.
[공급물 계약](import-pin-artifact-supply.md), [조사·검증 기록](../../engineering/IMPORT_PIN_STORAGE_REVIEW.md)을 함께 읽는다.

## 현재 source와 변경 목표

현재 Session의 `version_set_json`은 TEXT이며 owner와의 `(id, owner_member_id)` unique가 있다. NormalizationRun의 `instrument_terms_json`은 후속 실행 snapshot이지 Create 시점 terms 출처가 아니다.
현재 Go Selection/receipt·Store는 NativeOrigin을 전달하거나 저장하지 않는다. 새 provider를 연결하기 전에 그 차이를 해소해야 한다.

| 목표 | 기술 우선안 | 적용 전 조건 |
|---|---|---|
| Session당 원 출처 | `trading_import_pin_origins`의 Session ID PK·owner 복합 FK | 기존 Session/owner 제약·실제 설치 history 확인 |
| 필요한 역사 metadata | `trading_import_pin_artifacts`에 검증한 원 bytes를 content-addressed 보관 | artifact별 schema/예산·신뢰 경로·삭제/backup 검증 |
| 신규 출처 누락 감지 | Session의 nullable `native_pin_origin_id`로 원 출처를 명시 연결 | 기존 행은 NULL 유지. 신규 모든 writer의 필수 설정·FK 경합 검증 |
| legacy 읽기 | 별도 입증 inventory와 명시 decoder. 필요 시 proof 관계 설치 | 실제 DB 조사 전 proof row/decoder를 생성하지 않음 |

관계명/column은 구현 후보이며 제품 API·새 Aggregate/registry가 아니다. 각 값은 tradingrecord 소유다.
archive는 원 receipt를 읽기 위한 저장소다. 신규 profile/default 선택은 ADR-0003의 배포 manifest만 담당하며 DB에서 current를 고르는 경로를 만들지 않는다.

## 관계와 제약

### Session과 NativeOrigin

| 관계/필드 후보 | 저장·검증 의미 |
|---|---|
| Session.native_pin_origin_id | NULL 또는 자기 Session ID. 신규 ADR-085 Insert는 자기 ID 필수; 기존 NULL을 legacy 승인으로 해석하지 않음 |
| Origin.session_id / owner_member_id | Session ID PK, `(session_id, owner_member_id)` unique와 Session `(id, owner_member_id)` FK. 별도 Snowflake 없음 |
| Origin.hash_rule_id | `TRADING_IMPORT_NORMALIZATION_PIN_HASH_V1` 명시. 미래 규칙을 현재 decoder에 자동 수용하지 않음 |
| Origin.manifest_sha256 / profile_id | 원 manifest bytes와 그 안의 정확 profile. ID만으로 원 bytes를 대체하지 않음 |
| Origin.approval_evidence_sha256 | 실제 신뢰 검증을 거친 승인 artifact 참조 |
| Origin.terms_snapshot_id / terms_sha256 | 승인한 전체 catalog와 actual descriptor의 식별/무결성 참조 |

Origin은 Session/owner에 연결하고 Book을 중복 저장하지 않는 우선안이다. Book은 잠긴 Session→Book→Account 관계로 확인한다.
owner가 다르거나 Session pin/policy·원 선택 profile이 다르면 출처가 존재해도 Integrity다. 부모 FK 하나만으로 이 의미 비교가 완성되지 않는다.

Session `(native_pin_origin_id, owner_member_id)` → Origin `(session_id, owner_member_id)`의 **지연 FK**를 검토한다.
Session을 먼저 Insert하고 Origin을 넣은 뒤 commit 시 역참조까지 확인하는 구조다. Origin→Session FK와 자기 ID CHECK·유일성도 필요하다.
이 후보는 native로 표시된 Session의 출처 누락 commit을 막기 위한 것이다. 모든 신규 writer가 native 표시를 설정한다는 보장은 별도로 필요하다.
NULL을 허용하는 호환성 설치에서 FK만으로 미표시 신규 Insert까지 막았다고 주장하지 않는다. cutover writer inventory·권한/쓰기 경로 검증이 선행한다.

지연 FK는 오류를 commit까지 늦출 수 있다. SQL statement 성공·callback Result만으로 접수 성공을 반환하지 않고 실제 commit 뒤 반환한다.
원 출처 교체·nullable 되돌림·owner 이동은 일반 Update에서 금지한다. DB write privilege/trigger 후보와 애플리케이션 검사를 함께 검토한다.
명시 purge 시에는 Origin을 먼저 지운 뒤 Session을 같은 Tx에서 지우는 순서를 후보로 두고, 지연 역참조·실제 dependency 전체의 동작을 검증한다.
무검토 ON DELETE CASCADE를 추가하지 않는다. Session이 남아야 하는 raw-only에서는 Origin도 보존한다.

### 검증된 artifact 보관

초기 우선안은 작은 승인 metadata/terms를 PostgreSQL에 보관해 receipt 읽기의 필수 Object Storage 의존을 줄이는 것이다.
이미 검증한 공급물을 같은 business Tx에서 참조/확보하므로 DB 밖 object 삭제와 참조 adoption의 간격을 새로 만들지 않는다.
큰 binary/Compute spool·raw 금융 데이터는 이 archive에 넣지 않는다. 실제 payload/예산이 맞지 않으면 공급 계약을 재검토하며 몰래 Object 경로로 대체하지 않는다.

| Artifact 필드 후보 | 규칙 |
|---|---|
| content_sha256 | 원 bytes SHA-256 lowercase hex PK. VersionSet/input/result hash와 별도 |
| content_bytes | BYTEA 원문. UTF-8 artifact의 decode/재직렬화·줄바꿈 변경 없이 저장 |
| byte_count | 실제 octet length와 일치. role별 검증 예산도 적용 |

manifest/evidence/terms가 같은 archive를 참조할 수 있으나 digest만으로 artifact 역할/schema·신뢰를 승인하지 않는다.
선택한 참조 역할과 schema는 provider/원 receipt decoder가 검사한다. generic artifact FK는 해당 payload의 의미까지 증명하지 않는다.
동일 digest INSERT 충돌은 단순 성공으로 삼지 않고 기존 byte_count와 bytes를 대조한다. 다른 bytes면 안전하게 중단하며 기존 row를 UPDATE하지 않는다.
artifact를 읽어 사용하는 경계에서 bytes·digest·schema/참조 일관성을 검증한다. receipt 경로가 actual terms payload까지 읽어 신규 실행 승인을 다시 검사하는 뜻은 아니다.
pgcrypto 설치를 가정하지 않는다. 후속 fixture에서는 native sha256(bytea) CHECK와 원 bytes 대조를 검증했다. 실제 target/권한·저장/읽기/설치 방법의 채택은 별도다.

Origin→각 artifact의 FK는 삭제 제한을 기본 후보로 둔다. 참조 중 artifact를 수정/제거하는 경로는 두지 않는다.
GC가 필요하면 참조 adoption과 같은 DB row 잠금/삭제 순서를 따른다. 후속 fixture에서는 row lock 뒤 새 문장으로 참조를 재확인하고, DO NOTHING과 row lock 사이 삭제 gap을 known-abort/명시 재시도로 처리하는 경합을 검증했다. 실제 전체 writer 순서는 남아 있다. refcount나 `NOT EXISTS` 관측 하나로 실제 무참조를 확정하지 않는다.
최초 구현에서 별도 자동 GC·신규 TTL을 활성화할 필요는 없다. 실제 보존/정리 범위는 기존 lifecycle과 설치/복원 계획으로 확인한다.

공유 가능한 것은 검토한 공개 terms·서비스 배포 metadata뿐이다. 사용자 거래·owner별 선택/binding은 Origin/Session에 남기고 다른 owner에 노출하지 않는다.
승인 artifact에 금융/사용자 데이터·credential이 섞이면 공유 archive 후보에 넣지 않는다. 정본 lifecycle의 cross-owner 데이터 공유 금지를 유지한다.

## command Store와 같은 실제 Tx

Application은 기존 소비자 Tx 함수·Store를 유지한다. pgx/Scope와 archive SQL은 postgres adapter/조립 경계에 둔다.
Domain Session에는 manifest/file I/O나 approval artifact 전체를 넣지 않는다. 계산 pin은 Domain, 공급 출처는 명시적인 application 저장 값이다.

| 능력 | 후속 내부 계약 |
|---|---|
| 신규 준비 | [확정 소비자 계약](import-pin-consumer-contract.md)에 따라 PinnedValues/PreparedSelection을 분리. NativeOrigin·archive 원 bytes는 신규 준비에만 보유 |
| Insert | Session·native 표시·필요 archive·Origin을 같은 Tx에 저장하는 command-side 능력. 중간 상태를 반환하지 않음 |
| LoadCreationReceiptByID | 원 출처/legacy proof를 함께 로드. current provider/새 승인 조회 없이 복구 |
| Complete | 기존 namespace의 동일 inserted Session과 원 pin/출처 검증 후 원 mapping 확정 |

값/역할·Insert/Complete 보장과 준비 실패 replay-only/내부 miss 규칙은 [소비자 계약](import-pin-consumer-contract.md)으로 확정했다. 정확 메서드 인자는 실제 소비자 변경에서 정한다. 모든 Use Case interface·새 범용 artifact Repository를 만들지 않는다.
Go 값의 map/slice/byte buffer는 입력 보유권을 정하고 필요한 깊이로 복사한다. private field/constructor·export 여부 자체를 신뢰 증거로 쓰지 않는다.
큰 artifact를 receipt마다 반환/복제하지 않고 필요한 원 선택의 bounded projection만 반환한다. provider에는 완결된 immutable snapshot을 연결한다.

```text
Tx 밖: 신뢰된 manifest/evidence/terms 읽기·byte/digest·schema·identity·지원 검증
       → prepared 값/원 bytes 보유, ID 준비
Tx 안: request namespace fence → Account → Book → 기존 Session
       → 현재 owner/ACTIVE/삭제 Guard → 원 binding 비교
       → 승자 있음: 원 receipt/출처 로드; 후발 archive 후보 저장 없음
       → 신규: 필요한 archive를 digest 순서로 확보/대조
              → native 표시 Session + Origin Insert → 원 mapping Complete
       → 지연 FK 포함 COMMIT → Result
```

archive는 parent/Session 잠금 뒤 digest 오름차순으로 확보하는 후보로 둔다. GC/설치 경로가 역순으로 scope 잠금을 잡지 않게 한다.
유일 index 충돌·FK의 암묵 잠금·trigger까지 포함한 전체 writer graph 검증 전에는 삭제 정합성 gate를 닫지 않는다.
기존 scope-first writer와의 충돌을 이 순서만으로 해결했다고 하지 않는다. 이중 TR writer 없이 인계하더라도 Go 내부 writer/cleanup의 순서는 필요하다.

Session/Origin/archive/Complete 중 어느 단계든 실패하거나 known-abort면 같은 Tx를 rollback한다. 공유 archive의 기존 committed row는 그대로 둔다.
다른 Session이 참조하는 metadata를 보상 동작으로 지우지 않는다. 외부 공급물 읽기·ID 할당은 Tx 안으로 옮기지 않는다.
commit UNKNOWN은 결과를 반환하지 않고 원 key/fence·현재 Guard로 승자 Session/원 출처를 확인한다. 조회 miss·후발 candidate만으로 재접수나 출처 교체를 확정하지 않는다. 후속 [실제 UNKNOWN 격리 검증](../../engineering/IMPORT_PIN_UNKNOWN_RECOVERY_VERIFICATION.md)에서 retained native namespace의 미전송/응답 차단·in-flight miss/deadline·원 receipt 복구를 검증했다. 실제 수명/삭제/전체 writer·runtime 복구 수용은 별도다.

## legacy와 출처 부재 판별

| 저장 상태 | 처리 |
|---|---|
| native 표시 + exact Origin/참조 | 현재 Guard 뒤 원 metadata/pin/binding 검증·원 receipt 복구 |
| native 표시 + Origin/필수 metadata 누락·불일치 | Integrity. current/default·legacy decoder로 우회 금지 |
| 표시 NULL + Origin 존재 | 모순된 저장 상태로 중단. 자동 native 표시 보충 금지 |
| 표시/Origin 없음 + 입증한 legacy inventory exact 일치 | 명시 과거 decoder로 원 receipt 복구. 신규 ADR-085 승인 표시는 없음 |
| 표시/Origin 없음 + proof 없음/불명확 | 안전하게 중단. 생성 시각·nil·현재 decoder 성공만으로 legacy 판정 금지 |

legacy proof carrier의 우선 후보는 Session별 `(session_id, owner_member_id)` 관계와 검토된 immutable inventory artifact/entry 참조다.
inventory는 producer/reader profile·원 Session/Book/owner·정책/원 JSON·원 namespace mapping/fingerprint를 특정해야 한다.
허용 decoder 목록은 실제 inventory 조사로 한정한다. hash를 여러 규칙으로 계산해 맞는 것을 고르지 않는다.
설치 증거를 별도 보관하는 것은 원 Session/hash/JSON/mapping의 backfill과 구분한다. runtime lazy proof 생성·새 출처 부여는 하지 않는다.
실제 DB 미조사 상태에서 proof table/행·nullable 행의 허용 범위를 확정한 것은 아니다.

## 삭제·복원과 metadata 가용성

raw-only는 Session·Origin·원 metadata 연결을 보존한다. full Session/Book 삭제에서는 owner별 연결도 삭제 대상에 포함한다.
공유 artifact의 잔존이 삭제된 Session 접근을 허용하지 않는다. 정상 receipt/load 전에 현재 Guard를 확인하고 artifact를 public 조회 endpoint로 노출하지 않는다.
root purge 뒤의 최소 삭제 control에 manifest/profile/terms 내용을 임의 복제하지 않는다. 필요한 차단 증거는 기존 control/복원 계약을 따른다.
backup 복원은 Session/Origin/참조 artifact의 일관성과 tombstone 재적용을 검사한 뒤 접근을 열어야 한다.

receipt는 원 manifest의 선택 profile·정책/pin과 Origin/참조 식별을 검증하는 bounded 읽기를 우선안으로 둔다. actual terms 전체 decode·과거 binary 지원 확인은 실행 공급 경로에 둔다.
receipt에 필요한 역사 metadata 손상과 실행할 actual terms/과거 binary의 가용성을 구분한다.
정상 원 receipt는 현재 deployment/provider의 신규 지원이 없어도 복구해야 한다. 실행 값이 없으면 새 실행을 지원 불가로 처리하며 current terms로 메우지 않는다.

## 실행해야 할 수용 항목

아래 IPS-A는 전체 수용 계획 ID다. 후속 [검증 기록의 IPS별 상태](../../engineering/IMPORT_PIN_ORIGIN_SQL_VERIFICATION.md#ips-a-수용-범위)에서 실제 fixture 성공/부분 검증·미실행을 구분한다. 기존 [IPR-A/CIS-A](import-pin-provider.md#수용-계획)와 연결하며 정본 TR-ACC 완료를 대신하지 않는다.

| ID | 실제 검증 조건 |
|---|---|
| IPS-A01 | native 표시/Origin 양방향 FK·owner·자기 ID·중복/누락 commit 거절, 기존 NULL 행 무변경 |
| IPS-A02 | Session pin/policy와 archive profile/evidence/terms exact binding; 역할/schema 불일치 거절 |
| IPS-A03 | 원 bytes/byte_count/digest 보존, 동일 digest 중복 대조·불변성·정의한 payload 예산 |
| IPS-A04 | Origin/archive/Complete·지연 FK 실패 전체 rollback, commit 전 Result 미반환 |
| IPS-A05 | same key 승자/후발 prepared 불일치·current/provider 장애에도 원 출처 replay |
| IPS-A06 | commit 응답 유실/UNKNOWN을 원 key로 복구, 부재만으로 새 출처 생성 없음 |
| IPS-A07 | nil/unknown/검증된 legacy proof·producer 형식 미지원/손상 구분, 원 row/hash 무변경 |
| IPS-A08 | 원 full terms 공급·실제 Compute exact 비교·현재 terms 변경·duplicate instrument 거절 |
| IPS-A09 | raw-only 보존/full 삭제·shared artifact 참조 adoption 대 GC·late write·암묵 잠금 경합 |
| IPS-A10 | backup/history·Origin/metadata 손상·tombstone 복원 후 접근 차단, 실제 설치/upgrade 리허설 |

[공급 payload V1](import-pin-supply-contract.md)·[source 후보/격리 순서](import-pin-support-candidate.md)·[legacy 조사 절차](import-pin-legacy-inventory.md)를 후속 고정/관측했다. 실제 승인 신뢰 공급·행별 inventory/설치 조건은 남아 있다. 이 관계 후보의 IPS-A 격리 SQL 수용과 실제 인계 DB 적용은 구분한다.
provider·Port 변경·migration·HTTP를 이 문서만으로 활성화하지 않는다.
