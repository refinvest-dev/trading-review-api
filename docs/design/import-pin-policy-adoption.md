# ADR-085 Import pin 정책 적용과 구현 전 조건

상태: **정책 확정(2026-11-20)**. [Context ADR-085](https://github.com/refinvest-dev/context/blob/920967c2184405d25002a1c8e74c125b5b41d636/docs/DECISIONS.md#adr-085--import-pin-hash-terms-snapshot-and-approval-provenance)와 [Versioning §2.2](https://github.com/refinvest-dev/context/blob/920967c2184405d25002a1c8e74c125b5b41d636/docs/TRADING_VERSIONING.md#22-신규-import-normalization-pin-hash-규칙)가 제품 정본이다.
이 문서는 [ADR-0003](../adr/0003-manifest-backed-import-pins.md)·[manifest 파일 계약](import-pin-manifest.md)·[기존 접수 구현](../architecture/30-import-creation-admission.md)의 적용 경계를 연결한다.
정책 재승인과 실제 vector/저장/지원 수용을 구분한다. 이번에는 업무 코드·DB/OpenAPI·manifest 예시 값을 변경하지 않았다.

## 확정한 다섯 항목

| 항목 | 채택한 규칙 |
|---|---|
| hash | TRADING_IMPORT_NORMALIZATION_PIN_HASH_V1. component는 자기 hash 하나만 제외, composite는 child hash를 포함한 nested 전체에서 top 자기 hash만 제외. JCS/SHA-256 lowercase hex |
| 최초 profile | 신규 승인은 Normalizer + Reconstruction, analytics key 생략. 기존 optional 모델/legacy·V2 supplement는 유지 |
| terms | 지원 catalog·terms version map·실제 snapshot을 Create 이전에 승인/고정. 실행 시 원 값 공급, current/subset 재선택 없음 |
| 출처/legacy | 규칙·manifest/profile·승인 evidence·terms snapshot을 원 Session/mapping과 같은 실제 Tx에 연결. legacy는 입증한 과거 읽기 profile로 원 값 보존 |
| 승인/실패 | 구조·identity·실제 지원을 구분. 구성/hash/근거 오류는 provider 조립 실패, 신규 미지원/저장 이상은 기존 operation별 의미. 새 public code 없음 |

정확한 필드 집합/계산식은 정본을 따른다. Go struct의 임의 Marshal 결과를 규격으로 삼지 않는다.
canonical 규칙은 [RFC 8785](https://www.rfc-editor.org/rfc/rfc8785.html#section-3.2)의 UTF-16 key 정렬과 UTF-8 출력이다.
기존 input/result/flat engine hash 또는 정상 legacy에 JCS/새 projection을 소급 적용하지 않는다.

## 원 승인 출처의 저장 계약

신규 접수에는 최소한 원 Session 연결·명시 pin hash 규칙 ID·manifest byte SHA-256/profile ID·승인 evidence SHA-256·terms snapshot 식별/무결성 근거가 필요하다.
원 policy/VersionSet/mapping과 출처가 같은 선택을 가리키는지 검증한다. source ID나 로그/current 설정만으로 대체하지 않는다.
public DTO/VersionSet JSON에 공급 envelope 필드를 추가하는 결정이 아니다. 새로운 Aggregate나 registry table을 강제하지 않는다.

```text
Tx 밖: 승인한 manifest/profile + terms snapshot + 신뢰된 지원 근거 준비
  → DB Tx: namespace fence → 현재 parent/삭제 Guard
      기존 승자: 원 pin/출처/receipt 검증
      신규: Session + 원 mapping + 출처 연결 원자 확정
  → commit 뒤 원 SessionID
```

현재 Selection/ImportPinProfile·Store Insert/receipt에는 이 출처 최소 정보가 없다.
실제 provider 구현 전에 내부 C/Q/Result/Port 값·저장 column 또는 별도 관계·legacy NULL/미상 의미·receipt 로드·원자 저장을 상세 설계한다.
DB migration/운영 target을 자동 적용하거나 기존 행에 새 규칙을 default/backfill하지 않는다. 다른 멱등/삭제 carrier 전체를 이 규칙으로 재설계하지 않는다.
외부 artifact/terms I/O는 Tx 밖이고 같은 scope의 저장만 Tx 안이다. UNKNOWN/rollback/승자 replay에서 출처만 따로 확정하거나 후발 것으로 교체하지 않는다.

## terms와 profile 전환

초기 신규 승인 terms map은 nonempty이며 지원 catalog 전체를 고정한다. 실제 instrument ID/terms 값은 검증한 profile 산출물에서 정하며 이 문서가 임의 catalog를 활성화하지 않는다.
원 version과 actual descriptor의 불변 연결을 확인한다. 참조 중인 snapshot은 기존 보관/삭제·공유 자원 규칙에 따라 유지하며 무기한 binary 보관을 가정하지 않는다.
지원 catalog의 사용하지 않은 instrument 변경도 새 profile hash를 바꿀 수 있다. 현재 Session/Run의 pin은 원 값을 유지한다.
현재 empty map Domain 허용은 legacy/구조 표현이다. 새 provider가 empty map을 실행 가능한 승인 profile로 선택하는 예외는 없다.
Analytics 포함/null의 기존 raw pin을 정규화해 새 Normalization hash로 덮어쓰지 않는다. 신규 Analysis는 자기 admission에서 Revision·Analytics/config를 고정한다.

## receipt 복구와 실패

원 receipt 복구에는 오늘의 manifest/승인/terms provider나 과거 실행 binary의 신규 승인을 다시 요구하지 않는다.
현재 authority/owner/parent/삭제 Guard와 저장된 원 값/출처의 일관성은 검증한다. 실제 실행 지원 부재와 정상 접수 복구를 구분한다.
과거 source/형식과 원 binding이 입증된 legacy 읽기 profile은 유지한다. 새 규칙 출처가 없다는 이유로 이를 일괄 거절하지 않는다.
반대로 형식/관계가 불명확하면 안전하게 중단하고 맞는 hash 규칙을 추측하지 않는다. stored hash mismatch를 새 calculated 값으로 덮어써 숨기지 않는다.
아카이브/삭제·명시 cutover·raw-only의 기존 의미와 오류 호환을 유지한다.

## 확정과 구현 증거의 구분

| 대상 | 현재 상태 / 다음 산출물 |
|---|---|
| 의미·projection·초기 scope·terms·출처/실패 정책 | ADR-085로 확정. 과거 미결 문구 때문에 재승인하지 않음 |
| manifest envelope schema/예산/선택 | 기존 파일 계약 유지. shape example은 synthetic이며 새 승인 hash vector가 아님 |
| 정본 고정 vector | [신규 oracle](https://github.com/refinvest-dev/context/blob/8a2cc2302d5b58bf2fa2ce23d2d1c4cb0e21e3fc/fixtures/trading-import-pins/README.md): 6 pin/18 projection-byte-hash·동등 표현/거절·Node/Python 검증. production 지원 승인 아님 |
| 출처/terms carrier | 최소 의미 정보는 확정. 정확 DTO/저장 관계·SQL/FK/원자성/legacy 범위는 구현 전 설계/검증 |
| 실제 승인/배포 지원 | 신뢰된 evidence/불변 digest·Compute bridge·실제 terms 조합 검증 필요 |
| 운영/consumer | authority/HTTP·실제 UNKNOWN·전체 writer·기존 DB/ID/단일 writer·부하/복구 gate 유지 |

기존 Compute bridge는 exact 필드/terms를 비교하지만 nested component/composite hash를 재계산하지 않는다.
새 검증 소비자를 구현/수용하기 전 기존 bridge 성공을 ADR-085 지원 증거로 표시하지 않는다.
[원 출처/terms 논리 계약](import-pin-provenance-storage.md)을 작성했다. [물리 관계/Tx](import-pin-physical-storage.md)·[artifact 공급 경계](import-pin-artifact-supply.md)를 기술 우선안으로 상세화했다. [payload Schema/예산](import-pin-supply-contract.md)·[release 신뢰 입력/검증](import-pin-release-verification.md)과 [정적 검증](../../engineering/IMPORT_PIN_SUPPLY_CONTRACT_REVIEW.md)을 후속 고정했다. 실제 신뢰 공급/지원 보고서·legacy inventory와 실제 SQL/consumer 수용은 남아 있다. actual provider/route/Worker를 활성화하는 단계가 아니다.
[검토 기록](../../engineering/IMPORT_PIN_POLICY_ADOPTION.md)에서 실제 검사와 미실행 범위를 확인한다.
