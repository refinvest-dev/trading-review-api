# Native pin identity

이 package는 상위 importpins Adapter의 Native binding이 소비하는 ADR-085 N/R-only parser/canonical/hash를 소유한다.

일반 JCS/legacy decoder·승인 registry·HTTP API가 아니다. 초기 shape의 object/string과 UTF-16 key 정렬 범위만 검증한다.
normalizer/reconstruction 자기 hash를 뺀 component와 검증한 child hash를 포함한 composite를 비교한다.

기존 실험의 검증본을 모듈 소비 위치로 이관했으며 runtime은 experiment/testsupport·파일/DB/SDK를 의존하지 않는다.
[고정 Context oracle](../../../../../../../../experiments/importpinidentity/testdata/README.md)은 test-only로 기존 파일을 읽고 raw SHA까지 검사한다. 기대값을 새 구현으로 만들거나 oracle 파일을 변경하지 않았다.
원 실험과 이 package의 실행 증거·미실행 영역은 [검증 기록](../../../../../../../../engineering/IMPORT_PIN_VALUES_VERIFICATION.md)을 따른다.
