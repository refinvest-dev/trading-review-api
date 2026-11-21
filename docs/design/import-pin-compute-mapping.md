# Import pin과 Compute 실행 버전 대응 검토

상태: 고정 source의 **실제 bridge 존재와 비교 범위**를 확인했다. 아직 실제 manifest 승인/실행 호환성·legacy DB 수용을 증명하지 않았다.
[공급 파일 계약](import-pin-manifest.md)·[기존 승인/legacy 규칙](import-pin-provider.md)을 함께 읽는다.

## 세 표현의 구분

1. Session metadata: nested normalizer/reconstruction/선택 analytics·component/composite hash.
2. Normalization wire: [정본 identity](https://github.com/refinvest-dev/context/blob/ff7d0695c737c005d2f605699105bbbc8501273b/docs/TRADING_NORMALIZATION_IDENTITY.md)의 nested normalizer/reconstruction/top hash. analytics는 해당 wire에 없음.
3. 내부 engine: [SUPPORTED_VERSION_SET](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/trading_review/versions.py)의 flat NormalizationVersionSet.

Compute에 [supports_target_version_set bridge](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/contracts/normalization/identity.py)가 이미 있다. [executor](https://github.com/refinvest-dev/compute-api/blob/113b0e20b6d660c55ac4a7f3eb00ad10eb9ac963/src/refinvest/application/normalization_execution.py)의 `_version_set`은
실제 instruments의 terms map과 nested target 지원을 확인한 뒤 flat SUPPORTED_VERSION_SET을 반환한다.
따라서 nested/flat 차이를 bridge 부재로 해석하거나 Session JSON을 flat registry 값으로 교체하지 않는다.

| nested 값 | bridge의 실제 비교/변환 |
|---|---|
| normalizer.sourceDialectVersionsByArtifactRole | flat supported의 정확 role→version map과 비교 |
| adapterVersion·normalizerVersion·canonicalSchemaVersion | 각각 flat supported 필드와 비교 |
| normalizer.implementationDigest | supported.implementation_digest와 비교 |
| reconstructionPolicyVersion·reconciliationVersion | 각각 flat supported 필드와 비교 |
| reviewUnitSchemaVersion·evidenceSchemaVersion | 각각 flat supported 필드와 비교 |
| reconstruction.implementationDigest | 같은 supported.implementation_digest와 비교 |
| instrumentTermsVersionByInstrument | 실제 instruments에서 만든 terms map과 exact 비교 |
| component 두 hash·top composite hash | model에서 형태를 검사하지만 bridge 본문은 값을 재계산/비교하지 않음 |

현재 engine의 단일 구현 digest와 nested 단계별 digest의 연결은 source에 명시된 비교다. 서로 다른 두 digest를 승인하려면 해당 Compute 지원 근거가 추가로 필요하다.
terms가 미확정인 Create 단계의 명시 empty map이 실행 단계의 실제 terms 비교를 면제하지 않는다. 후속 Validate에서의 terms/pin 고정 경계는 정본과 별도로 정합화해야 한다.
Session에 Analytics가 있더라도 normalization projection으로 임의 삭제한 뒤 composite hash를 재정의하지 않는다. 현재 실행 input 계약과 Create pin의 적용 범위를 먼저 확인한다.

## hash와 vector가 증명하는 것

| 근거 | 증명 범위 | 증명하지 않는 것 |
|---|---|---|
| [Core 설정 검사](https://github.com/refinvest-dev/core-api/blob/a25422c12a781d854713defc2f9cf4169aed70e2/app/src/main/kotlin/com/refinvest/core/config/TradingVersionConfiguration.kt) | 필수 필드·hash 문자열 형태 등의 조건 | canonical component/composite hash 재계산·배포 지원 승인 |
| Compute nested model/bridge | nested 형태·exact 지원 필드/terms 비교 | nested 세 hash의 canonical 재검증 |
| flat engine registry build | flat 전용 `_without_hash` projection의 hash 계산 | nested component/composite hash와 동등한 codec이라는 사실 |
| [Context identity vector 설명](https://github.com/refinvest-dev/context/blob/ff7d0695c737c005d2f605699105bbbc8501273b/fixtures/trading-normalization/README.md) | 원 nested 값을 포함한 input identity의 bytes/hash | 내부 component hash 승인·실제 registry 조합 |

기존 vector의 component c/d/e 반복 hash는 input identity byte 검증용 synthetic 값이라고 정본이 명시한다.
inputSetHash가 정상 계산됐다고 내부 component hash까지 검증된 것은 아니다. 원 vector는 보존하고 신규 승인 vector로 재명명/복사하지 않는다.
일반 JSON 직렬화에서 hash 필드를 뺀 값을 새로운 정본으로 추정하지 않는다. self hash 포함/제외·composite 범위·scoped JCS 규칙은 ADR-085로 확정했으며 신규 고정 vector/실제 검증 소비자는 후속이다.

## source/fixture legacy inventory

| 자료 | 확인한 사실 | 남은 확인 |
|---|---|---|
| Core producer | configured JSON 구조 검사 후 재직렬화된 원 값 저장 | 실제 행의 형식·unknown/누락 필드·생성 이력·mapping/owner/parent |
| Context identity fixture | synthetic component hash임이 명시됨 | 실제 등록 profile/배포 evidence와 별도 |
| Go Create codec/test fixture | bounded receipt·원문 구조를 검증, 합성 profile 사용 | 실제 과거 decoder 목록·canonical identity 검증·운영 DB 호환성 |

이는 repository source/fixture inventory다. 실제 DB를 조회하거나 모든 legacy 행이 이 형태라고 확인하지 않았다.
현재 strict codec 미지원과 실제 손상을 구분하는 정책은 유지한다. 여기서 새로운 permissive decoder나 자동 backfill을 추가하지 않는다.

신규 계산/초기 scope·terms/출처 규칙은 [ADR-085 적용](import-pin-policy-adoption.md)으로 확정됐다. 위 source 관측과 과거 정책/shape vector는 실제 새 지원 증거가 아니다.

## 남은 gate와 다음 순서

1. [ADR-085 신규 고정 vector](https://github.com/refinvest-dev/context/blob/8a2cc2302d5b58bf2fa2ce23d2d1c4cb0e21e3fc/fixtures/trading-import-pins/README.md)의 Node/Python 검증을 연결했다. 기존 input/result/flat hash와 vector는 유지하며 실제 Go/Compute consumer 구현은 후속이다.
2. 초기 Normalizer/Reconstruction·nonempty 지원 catalog/실제 terms snapshot의 구체 profile을 정본/Compute와 대조하고 실제 지원을 입증한다. 정책 범위는 ADR-085를 따른다.
3. 승인 근거 artifact·배포 digest의 신뢰된 전달/검증 방법과 read-only legacy DB inventory 범위를 확정한다.
4. [source 후보/실행 관측](import-pin-support-candidate.md)에서 bridge/actual terms 차이·USDT identity와 [legacy 집계](../../engineering/import-pin-readiness/README.md)를 확인했다. 다음은 Go 신규 identity 격리 구현이며, 실제 profile/지원 근거·provider 연결/운영 수용은 별도 단계다.

이번 문서/파일 Schema 통과는 위 gate의 완료나 실제 실행/배포 승인이 아니다. [검토 기록](../../engineering/IMPORT_PIN_MANIFEST_REVIEW.md)을 따른다.
