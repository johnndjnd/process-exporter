最开始的README.md见https://github.com/ncabatoff/process-exporter/blob/master/README.md

在原始代码的基础上，做了一下改进：
1. 支持新的config格式，监控选定的进程
  + 参数含义：
    + **workers**：  监听的worker进程，启动命令形如 worker xxx.cfg ，xxx在配置文件指定
    + **trade_accs**: 监听trader进程  启动命令形如 trader td-xxx.cfg  ，xxx在配置文件指定
    + **marketdatas**: 监听marketdata进程 启动命令如marketdata md-xxx.cfg  ，xxx在配置文件指定
    + **signals**：监听的strategy进程，启动命令形如 strategy xxx.cfg  ，xxx在配置文件指定
    + **signal_wolverine**：监听的strategy进程，启动命令形如 strategy xxx.cfg  ，xxx在配置文件指定
    + **strategies**：监听的strategy进程，启动命令形如 strategy xxx.cfg  ，xxx在配置文件指定
    + 暂无作用的参数：trade_type,positions,signal_type,end,cold_start
    + **启动命令格式需与上述例子相同**，否则极有可能**无法监测**相关进程
    + 若有上诉类似进程启动，但未在配置文件注明，exporter也会将该进程上传
2. 启动命令
 ``` bash
 process-exporter -config.path your/config -trade.config.path your/trade/config
 ```

3. 在原有的配置文件上新增配置模块cmd，用于精确匹配某进程,同时，当指定进程未运行时，也会进行上报

**注意：**  name中不可使用{{.ExeBase}}，{{.ExeFull}}之外的占位符,，否则会报错
  + 示例配置文件如下：
``` yaml
process_names:
  - name: "{{.ExeBase}}:maxpos_control"
    cmd: "python3 maxpos_control.py"  
```

4. 支持热重载加载新配置文件
  命令为 process-exporter -config.reload yourconfig.yml ,exporter会根据trade_mode自动更换相应配置文件
5. 在特定时间段发送正常数据（如进程重启时）
  process-exporter --send.fixed.metrics Num(如3，单位为分钟)

6. 增加 need_worker参数
  + 该参数为true时，若worker进程未运行，则不上传其他进程数据；false时，即使worker进程未运行，也会上传其他进程数据
  + 默认为true 