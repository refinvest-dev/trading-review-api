# Import pin 원 출처 저장·terms 공급 계약

상태: [ADR-085 정본](https://github.com/refinvest-dev/context/blob/8a2cc2302d5b58bf2fa2ce23d2d1c4cb0e21e3fc/docs/TRADING_VERSIONING.md#22-신규-import-normalization-pin-hash-규칙)에 따른 **구현 전 논리 저장/공급 계약**이다. [값/순수 Native binding](../architecture/31-import-pin-values.md)은 추가했고, 실제 Create Store/원 receipt·SQL/migration에는 연결하지 않았다.
[확정 소비자 계약](import-pin-consumer-contract.md)·[물리 관계/Tx 우선안](import-pin-physical-storage.md)·[artifact/terms 공급](import-pin-artifact-supply.md)·[검토 기록](../../engineering/IMPORT_PIN_STORAGE_REVIEW.md)으로 상세화했다.
[정책 적용](import-pin-policy-adoption.md)과 [신규 고정 vector](https://github.com/refinvest-dev/context/blob/8a2cc2302d5b58bf2fa2ce23d2d1c4cb0e21e3fc/fixtures/trading-import-pins/README.md)를 함께 읽는다. vector는 hash identity만 검증하며 실제 terms/registry/배포 승인이 아니다.

## 소유권과 값

출처 연결은 tradingrecord가 소유하는 ImportSession의 immutable 부속 값이다. 새 Aggregate/Workflow Engine·Snowflake ID를 만들지 않는다.
Domain Session은 정책/계산 pin을 소유하고 deployment manifest/file I/O는 모른다. Application은 trusted provider가 준비한 계산 pin과 출처를 함께 다룬다.
공급 artifact의 profile ID는 기술 식별자이며 Aggregate ID와 혼용하지 않는다.

| 경계 값 | 필요한 내용 |
|---|---|
| PreparedSelection | PinnedValues·NativeOrigin·검증한 ArchiveInputs. 신규 접수 전용이며 원 receipt와 분리 |
| PinnedValues | exact Policy/Versions·원 VersionSet JSON. 준비/읽기의 공통 값이며 승인 증거가 아님 |
| NativeOrigin | hash 규칙 ID·manifest byte SHA-256/profile ID·승인 evidence SHA-256·terms snapshot 식별/무결성 참조 |
| CreationReceipt | 기존 owner/parent/pin/상태 값 + 원 NativeOrigin 또는 입증된 LegacyReadProof |
| PinnedTermsSnapshot | 원 instrument→terms version과 실제 descriptor 값·불변 공급물 식별/무결성 근거 |

기본 이름/역할·메모리 보유·오류/replay는 [소비자 계약](import-pin-consumer-contract.md)으로 확정했다. API DTO/새 Go package를 선제 생성하는 뜻은 아니다. export된 값이나 caller-supplied struct 자체를 승인 증거로 삼지 않는다.
NativeOrigin의 hash 규칙은 `TRADING_IMPORT_NORMALIZATION_PIN_HASH_V1`이고 어떤 계산식을 적용했는지 원 접수에서 구분한다.
provenance를 public VersionSet JSON·request A/composite hash projection에 삽입하지 않는다.

## 저장과 동일 Tx

Session ID에 종속된 0..1 출처 관계를 기본 carrier 후보로 둔다. 신규 ADR-085 접수는 반드시 정확히 1개이며 nullable 부재를 자동 legacy로 해석하지 않는다.
Session/owner/Book 관계와 원 policy/pin/선택 출처의 일관성·Session당 유일성·출처 불변성을 실제 FK/SQL/제약으로 검증해야 한다.
전체 승인 파일을 Session마다 복제하는 방식이나 임의 Update/SaveAll은 도입하지 않는다. 역사 metadata를 보존하는 최소 저장 형태와 참조 carrier는 실제 DB inventory/삭제 경계와 함께 고정한다.

| Store 능력 | 소비자가 요구하는 성질 |
|---|---|
| Lookup / AcquireFence | 기존 owner+operation+key namespace 직렬화. miss만으로 신규 확정 금지 |
| LoadCreationReceiptByID | 원 pin/출처 또는 검증된 legacy proof를 같은 실제 Tx에서 읽음. 현재 provider로 재선택하지 않음 |
| Insert | Session·원 NativeOrigin/참조를 함께 저장하고 실제 저장값을 반환. 둘 중 일부만 성공하면 오류 |
| Complete | 동일 Session/원 pin/출처의 receipt를 연결. 후발 candidate의 ID/출처로 승자를 덮어쓰지 않음 |

일반 조회 Reader와 분리된 command Store 계약이다. 정확 메서드명/내부 값·증분 변경은 실제 소비자 구현 전에 확정한다.
Tx scope/pgx는 composition/adapter만 받고 Application은 소비자 Tx 함수/작은 Store를 사용한다.
새 DB 관계/column을 적용한 사실이나 FK가 모든 writer/삭제 경합을 보장한다는 주장은 아니다.

```text
Tx 밖: 승인 metadata/terms 공급·원 byte/digest·profile·지원 조합 검증
  → 사전 조회 miss는 advisory; 실제 fence/현재 Guard 재검증
  → 최종 동일 Tx:
      승자 있음 → 원 pin/출처/현재 Guard로 receipt 복구
      신규 → New Session + NativeOrigin/참조 Insert + mapping Complete
  → commit 뒤 Result
```

Session Insert 뒤 출처 실패·출처 저장 뒤 Complete 실패·commit known-abort는 전체 rollback한다.
UNKNOWN이면 원 key로 같은 fence와 원 출처를 재조회하고 새 key/current/metadata로 보정하지 않는다.
파일/Object/Compute I/O와 durable ID 할당은 DB Tx 밖이다. callback goroutine/중첩 Runner/pool fallback을 추가하지 않는다.

## 부재와 legacy 판별

| receipt 저장 상태 | 동작 |
|---|---|
| 정상 신규 Session + 대응 NativeOrigin | 원 pin/hash 규칙·manifest/profile·현재 Guard 일관성 검증 |
| 신규에 필요한 출처 없음/불일치 | 안전한 저장 정합성 오류. nil→legacy 변환 금지 |
| 입증된 과거 producer/형식·원 binding의 LegacyReadProof | 그 읽기 profile로 원 receipt 복구. ADR-085 신규 승인으로 표시하지 않음 |
| 출처도 과거 proof도 불명확 | 안전하게 중단, hash가 맞아 보이는 규칙 추측·자동 backfill 없음 |

기존 행의 nil/생성 시각 추정만으로 legacy를 허용하지 않는다. source/형식/원 Session binding이 입증된 inventory/읽기 근거가 필요하다.
실제 legacy proof의 저장/조회 carrier는 DB 조사 뒤 정하며 새 규칙 출처를 기존 행에 default로 채우지 않는다.
현재 Go receipt/Selection에는 NativeOrigin/LegacyReadProof가 없으므로 이 문서의 판별·원자 저장이 구현된 것은 아니다.

## 실제 terms와 metadata 공급

승인 profile의 전체 지원 catalog와 원 terms map·actual descriptor가 exact 일치해야 한다. snapshot 자체의 신뢰된 식별/무결성과 version→실제 값 연결을 검증한다.
version 이름만 같다고 current 설정의 값으로 대체하지 않는다. 실행 입력에는 원 snapshot을 사용하고 Compute bridge의 exact 비교를 유지한다.
normalizer/reconstruction component digest와 실제 배포물의 연결도 승인 evidence로 확인한다. vector의 합성 digest/terms는 이런 근거가 아니다.

receipt 복구는 오늘 manifest/evidence/terms provider나 과거 실행 binary에 신규 실행 승인을 다시 요청하지 않는다.
저장된 원 pin/출처와 읽기 metadata를 검증하며 실제 terms 값 부재는 해당 실행 가능성과 구분한다.
historical metadata를 current 목록/변경 가능한 경로/휘발 로그만으로 보관하지 않는다. 공유 자원/terms의 보관·삭제와 현재 owner/삭제 Guard는 기존 정책을 따른다.
DB에 참조가 있다는 사실만으로 Object 부재 방지·purge/adoption 경합·복원 완료를 증명하지 않는다. 실제 source/SQL lock graph와 관련 수용이 남아 있다.

## 다음 구현 전 검증

IPR-A03의 hash oracle은 [신규 vector](https://github.com/refinvest-dev/context/blob/8a2cc2302d5b58bf2fa2ce23d2d1c4cb0e21e3fc/fixtures/trading-import-pins/README.md)로 구체화했다. production Go hasher/Compute 검증 소비자는 아직 없다.
Session 종속 Origin·metadata archive·native 표시/지연 FK 후보와 공급/legacy 경계를 후속 설계했다. 다음은 artifact exact schema/예산·신뢰 경로·실제 inventory/설치 근거와 FK/유일/불변성·rollback/UNKNOWN·삭제 경합의 검증이다.
이는 확정 정책을 다시 승인받는 단계가 아니라 물리/소비자 계약과 증거를 만드는 단계다. provider/migration/HTTP를 자동 활성화하지 않는다.
