import 'package:json_annotation/json_annotation.dart';
import 'package:measure_flutter/src/serialization/json_serializable.dart';

part 'long_click_data.g.dart';

@JsonSerializable()
class LongClickData implements JsonSerialized {
  final String target;
  @JsonKey(name: "target_id")
  final String? targetId;
  final String? label;
  @JsonKey(name: "semantic_label")
  final String? semanticLabel;
  final double x;
  final double y;
  @JsonKey(name: "touch_down_time")
  final int? touchDownTime;
  @JsonKey(name: "touch_up_time")
  final int? touchUpTime;
  final int? width;
  final int? height;

  LongClickData(
      {required this.target,
      this.targetId,
      this.label,
      this.semanticLabel,
      required this.x,
      required this.y,
      required this.touchDownTime,
      required this.touchUpTime,
      this.width,
      this.height});

  @override
  Map<String, dynamic> toJson() => _$LongClickDataToJson(this);

  static LongClickData fromJson(Map<String, dynamic> json) =>
      _$LongClickDataFromJson(json);
}
