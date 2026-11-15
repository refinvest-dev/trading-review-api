# Receipt 필드·근거·key 보호 상세 검토

작성일: 2026-11-15. Go 기준 `375848c9579d768bce521f355ed06f4714b30201`, Context `0f089d1a317466e8df635e6a48eb5b0ff7d593d6`.
[선행 Go #71](https://github.com/refinvest-dev/trading-review-api/pull/71)은 병합됐다. 기존 보존 정책/Tx 설계를 반복 채택하지 않고 후속 저장 자료를 구체화한다.

## 검토 결과

[descriptor/decision](../docs/design/workflow-receipt-storage/descriptor-and-decision.md)에 현재 V2 DRAFT의 전체 request·full Target/Config 경로와 원 decision 의미를 매핑했다.
[witness/진단](../docs/design/workflow-receipt-storage/witness-and-diagnostics.md)에는 정상 legacy 부족을 증명할 최소 자료·동수명 ref·진단 allowlist를 분리했다.
[key/control](../docs/design/workflow-receipt-storage/key-and-control-protection.md)은 keyed lookup tag·제한된 encrypted key capsule·root 독립 control 참조와 쓰기 차단 정비 회전을 기술 권고로 제안한다.
[codec/legacy](../docs/design/workflow-receipt-storage/legacy-and-codec.md)는 손실 없는 저장·presence/큰 값·nested extension·정확 상한/기존 fingerprint 이력의 미확정 조건을 구분한다.

namespace는 기존 owner+operation+key이며 crypto epoch/Book/profile로 분리하지 않는다. key capsule은 허용된 최소 key 참조에 한정하고 원 request/Config/result를 retired 자료에 남기지 않는다.
회전의 온라인 mixed epoch 유일성을 입증했다고 주장하지 않는다. 모든 receipt writer 차단·UNKNOWN 해소·bounded shadow/coverage 검증·원자 profile 전환이 초기 권고다.
구체 crypto primitive/KMS·보안 검토/키 custody·정비 SLA 수용은 미실행 gate다. 새 key/.env·SQL/DDL·업무 codec/cleanup을 구현하지 않았다.

## 발견한 계약/크기 경계

- AnalysisConfig 최상위 closed와 달리 일부 nested schema의 extension 허용이 남아 있다. typed decode로 조용히 버리거나 Go만 새400을 만들지 않는다.
- timestamp/extension 동등성은 schema의 format만으로 완결되지 않는다. lossless 보존과 실행/비교 의미의 확정을 구분한다.
- Target map/string 등에 정확 길이/카디널리티 상한이 없는 부분은 실제 profile/inventory 대조가 필요하다. 임의 수치를 확정 wire 제약으로 기록하지 않았다.
- Core fingerprint/resource_id만으로 새 원 admission/descriptor/audit를 복원할 수 없다. legacy 자료/clock/crypto 이관 근거가 없으면 활성화/인계를 중단한다.

이 내용은 정책 기간 재승인 사유가 아니며 관련 profile의 문서/producer/consumer·물리/보안 구현 gate다. Context 정본은 읽기 전용으로 유지했다.

## 실제 확인과 미실행

Context #75와 Go #71 병합·여섯 저장소의 local/remote main 일치를 조사했다.
Core snapshot #139 병합과 head `a8d68fd8acafd85e006e7a60feb3c566d4c2c9bd`의 기존 CI 성공을 재확인했다.
Core `c450aeb331bdc90d5cb1cdca5a2638012a1f7d91`에서 위 Context 기준 문서63개 sync 검사를 통과했다. snapshot apply/agent merge는 하지 않았다.
이번 변경은 Markdown뿐이다. 링크/anchor·고정 source·fence/공백·허용 범위·전체 Go 상대 링크와 보호 파일20개의 hash를 검사하고 최종 집계는 PR에 기록한다.
현재 YAML의 request/Target/Config 등 선언 필드55개가 문서에 포함됨과 internal admission의 public request schema 참조를 읽기 전용으로 대조했다. nested open schema4개를 확인했다. 이 대조는 codec/equality/semantic 테스트 실행이 아니다.
Context checker·OpenAPI/hash가 바뀌지 않아 무변경 정적 checker를 재실행하지 않고 과거 집계를 새 검증 결과로 사용하지 않는다.
새 SQL/EXPLAIN·Store/HTTP/Worker·codec/crypto·경합/UNKNOWN·실제 부재·key 회전/backup restore·이관·E2E는 미실행이다.
기존 Go CI 기술 검사는 신규 receipt 업무/보안 수용 증거가 아니다. 다음은 물리 제약/FK/index/SQL·전체 writer graph와 위 profile gap의 구현 전 정리다.
